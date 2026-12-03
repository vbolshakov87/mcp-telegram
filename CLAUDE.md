# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project

Go MCP server (stdio) that connects an MCP client to a **real Telegram user account** over MTProto (User API, not a bot). Built on `gotd/td` and the official `modelcontextprotocol/go-sdk`. Module path: `github.com/Prgebish/mcp-telegram`. Go 1.26+.

## Commands

```bash
go build ./...                       # build everything
go build ./cmd/mcp-telegram          # build the binary
go test ./... -race                  # tests (CI runs with -race)
go test ./internal/tools -run TestHistory -v   # single package / test
go vet ./...

# Running locally (needs TG_APP_ID / TG_API_HASH from my.telegram.org; see config.example.yaml)
./mcp-telegram auth  --config config.yaml   # interactive login, writes session file
./mcp-telegram serve --config config.yaml   # MCP server on stdio
```

CI (`.github/workflows/ci.yml`) runs build, `test -race`, and vet on pushes/PRs to `main`; actions are pinned by commit SHA. There is deliberately no release pipeline, npm package or Homebrew formula: the only supported install is building from source.

Check dependencies with `go run golang.org/x/vuln/cmd/govulncheck@latest ./...`.

## Architecture

Request flow for every tool call:

```
MCP client → tools handler → Deps.Resolver.ResolvePeerForTool(ref)
           → Deps.ACL.Allowed(identity, perm) → Deps.API (tg.Client) → ratelimit middleware → Telegram
```

- **`cmd/mcp-telegram/main.go`** — `auth` and `serve` subcommands (a bare `--config` is accepted as `serve` for backward compat). `serve` wires config → ACL checker → rate limiter → Telegram client → `tools.Register`. `peerResolver` adapts the concrete client to the `tools.PeerResolver` interface.
- **`internal/telegram`** — long-lived client. `Start` runs `telegram.Client.Run` in a goroutine and blocks until ready; `API()`/`Peers()` block on the ready channel. Peers are resolved **lazily** via `peers.Manager` (no dialog warm-up at startup, to avoid `FLOOD_WAIT`); an update handler feeds users/chats from incoming updates into the peer cache. `peers.go` maps reference strings (`@username`, `+phone`, `user:ID`, `chat:ID`, `channel:ID`) to peers and to `acl.PeerIdentity`.
- **`internal/acl`** — default-deny whitelist. Rules are compiled once into matchers; permissions are **merged** across all matching rules (a peer matched by both `@name` and `user:ID` gets the union). `Allowed` gates per-permission access; `MatchesAny` is used by `tg_dialogs` to filter the list.
- **`internal/ratelimit`** — a single global token bucket installed as a gotd `telegram.Middleware`, so it throttles every RPC, including ones made internally by `peers.Manager`.
- **`internal/config`** — YAML with `os.ExpandEnv` applied to the raw file before parsing, `~` expansion for paths, defaults, and validation. `LoadTelegram` loads only the telegram section (used by `auth`, which doesn't need a valid ACL).
- **`internal/tools`** — one file per tool (`tg_me`, `tg_dialogs`, `tg_history`, `tg_search`, `tg_send`, `tg_forward`, `tg_draft`, `tg_mark_read`), all registered in `tools.go`. Tools depend only on the `Deps` struct and the `Peer`/`ChannelPeer`/`PeerResolver` interfaces, never on `internal/telegram` directly.

### Conventions when adding or changing a tool

- Split into `registerX` (schema + `mcp.ToolAnnotations`) and a testable `handleX(ctx, deps, input) *mcp.CallToolResult`.
- Resolve and authorize every chat reference with `resolveAuthorized(ctx, deps, field, ref, perm)` before calling the API. It returns one identical error for "cannot resolve" and "not whitelisted" (the real reason goes to `slog`), so tool output can't be used to probe which peers exist; don't put resolver errors in tool output. `tg_forward` requires `read` on the source and `send` on the destination.
- Output that carries message text starts with `untrustedNotice`, and the tool description ends with `untrustedHint`. Pass message text through `indentContinuation` and sender names or chat titles through `singleLine`, so sender-supplied line breaks cannot forge an output line. Output that lists only names and titles starts with `untrustedNamesNotice` (see `tg_dialogs`).
- Media downloads go through `downloadPhoto`/`downloadDocument`, which enforce `media.max_file_size_mb`, skip files already complete on disk, and build file names only from chat ID, message ID and `safeExt`. They write through `streamToFile` (temp file, then rename), never by opening the final path, so a symlink planted under the predictable name is replaced instead of followed.
- Return user-facing failures via `toolError(...)` (`IsError: true`), not Go errors.
- Channels/supergroups need channel-specific RPCs; type-switch on `ChannelPeer` (see `markread.go`).
- Filesystem access must go through `isPathUnder`, which resolves symlinks: `tg_send` may only read from `media.allowed_upload_dirs` (sending files is disabled if it's unset), and `download_to` must stay under `media.directory`.
- Never expose Telegram access hashes in tool output, and never log API hashes or session data.
- Register the tool in `Register` in `tools.go`, and update the tool table in `README.md`.

### Testing

Tool tests don't touch the network. `internal/tools/mock_test.go` provides `mockResolver` / `dynamicMockResolver`, mock peers, and `mockTgClient(handler)`, which builds a real `*tg.Client` over a fake `Invoker`. Handlers type-switch on the request (`bin.Encoder`) and fill in the response (`bin.Decoder`). `newTestDeps(resolver, api, perms...)` builds `Deps` with an ACL that grants `perms` to `@testchat`.
