#!/bin/bash
# Start or restart the Telegram MCP server.
#
# The server speaks MCP over stdio, so it cannot run on its own: each client
# (Claude Code, Claude Desktop) launches its own copy through run-mcp.sh.
# "Restart" therefore means: rebuild the binary, stop the copies that are
# running, check that a fresh one can connect to Telegram, and have the
# clients launch it again.
#
# Usage:
#   ./start.sh             rebuild, stop running servers, check startup
#   ./start.sh --desktop   the same, then quit and reopen Claude Desktop
#   ./start.sh --no-build  skip the rebuild
set -euo pipefail
cd "$(dirname "$0")"

build=1
desktop=0
for arg in "$@"; do
	case "$arg" in
	--desktop) desktop=1 ;;
	--no-build) build=0 ;;
	-h | --help)
		sed -n '2,13p' "$0" | sed 's/^# \{0,1\}//'
		exit 0
		;;
	*)
		echo "unknown option: $arg (try --help)" >&2
		exit 2
		;;
	esac
done

for f in .env config.yaml run-mcp.sh; do
	if [ ! -e "$f" ]; then
		echo "missing $f in $(pwd)" >&2
		exit 1
	fi
done

if [ "$build" -eq 1 ]; then
	echo "==> Building mcp-telegram"
	go build ./cmd/mcp-telegram
fi

# Stop every running copy, so that no old binary stays connected and only one
# process at a time uses the Telegram session.
running() { pgrep -f 'mcp-telegram serve' || true; }

pids=$(running)
if [ -n "$pids" ]; then
	echo "==> Stopping running servers:" $pids
	# shellcheck disable=SC2086
	kill $pids 2>/dev/null || true
	for _ in 1 2 3 4 5 6 7 8 9 10; do
		[ -z "$(running)" ] && break
		sleep 0.5
	done
	pids=$(running)
	if [ -n "$pids" ]; then
		# shellcheck disable=SC2086
		kill -9 $pids 2>/dev/null || true
	fi
else
	echo "==> No server was running"
fi

# Start one copy with no client attached and wait until it reports that it
# connected to Telegram, or that it failed.
echo "==> Checking that the server starts"
log=$(mktemp)
trap 'rm -f "$log"' EXIT
./run-mcp.sh </dev/null >/dev/null 2>"$log" &
check=$!
result=timeout
for _ in $(seq 1 40); do
	if grep -q 'MCP server starting' "$log"; then
		result=ok
		break
	fi
	if grep -q 'level=ERROR' "$log" || ! kill -0 "$check" 2>/dev/null; then
		result=failed
		break
	fi
	sleep 0.5
done
pkill -P "$check" 2>/dev/null || true
kill "$check" 2>/dev/null || true
wait "$check" 2>/dev/null || true
leftover=$(running)
if [ -n "$leftover" ]; then
	# shellcheck disable=SC2086
	kill $leftover 2>/dev/null || true
fi

if [ "$result" != ok ]; then
	echo "Server did not start ($result). Its output:" >&2
	cat "$log" >&2
	if grep -q 'AUTH_KEY_DUPLICATED' "$log"; then
		cat >&2 <<-'EOF'

			Telegram rejected the session key. Log in again:
			  mv ~/.config/mcp-telegram/session.json ~/.config/mcp-telegram/session.json.dead
			  set -a; . ./.env; set +a
			  ./mcp-telegram auth --config config.yaml
		EOF
	fi
	exit 1
fi
echo "    Connected to Telegram."

if [ "$desktop" -eq 1 ]; then
	echo "==> Restarting Claude Desktop"
	osascript -e 'tell application "Claude" to quit' 2>/dev/null || true
	for _ in $(seq 1 20); do
		pgrep -x Claude >/dev/null || break
		sleep 0.5
	done
	open -a Claude
fi

echo
echo "Done. The clients start the server themselves:"
echo "  Claude Code:    /mcp -> telegram -> Reconnect (in each open session)"
if [ "$desktop" -eq 1 ]; then
	echo "  Claude Desktop: restarted"
else
	echo "  Claude Desktop: quit and reopen it, or rerun with --desktop"
fi
