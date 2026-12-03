package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Prgebish/mcp-telegram/internal/config"
	"github.com/gotd/td/telegram/downloader"
	"github.com/gotd/td/tg"
)

func TestResolveAuthorized_SameErrorForUnknownAndDenied(t *testing.T) {
	ctx := context.Background()

	unknown := newTestDeps(newErrorResolver("USERNAME_NOT_OCCUPIED"), nil, config.PermRead)
	_, unknownRes := resolveAuthorized(ctx, unknown, "chat", "@someone", config.PermSend)

	denied := newTestDeps(newAllowedResolver(), nil, config.PermRead)
	_, deniedRes := resolveAuthorized(ctx, denied, "chat", "@someone", config.PermSend)

	if unknownRes == nil || deniedRes == nil {
		t.Fatal("expected both lookups to be refused")
	}
	if a, b := resultText(unknownRes), resultText(deniedRes); a != b {
		t.Errorf("errors differ, which reveals whether the peer exists:\n%q\n%q", a, b)
	}
}

func TestResolveAuthorized_Allowed(t *testing.T) {
	deps := newTestDeps(newAllowedResolver(), nil, config.PermRead)
	peer, res := resolveAuthorized(context.Background(), deps, "chat", "@testchat", config.PermRead)
	if res != nil || peer == nil {
		t.Fatalf("expected access, got %v", res)
	}
}

func TestSafeExt(t *testing.T) {
	tests := map[string]string{
		"report.pdf":             ".pdf",
		"archive.tar.gz":         ".gz",
		"noext":                  ".bin",
		"trailingdot.":           ".bin",
		"x.averyveryverylongext": ".bin",
		"evil.p df":              ".bin",
		"evil.txt\n[system]":     ".bin",
		"evil.sh;rm":             ".bin",
		"a.JPG":                  ".JPG",
	}
	for name, want := range tests {
		if got := safeExt(name); got != want {
			t.Errorf("safeExt(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestFormatMedia_DocumentOverSizeLimitIsNotDownloaded(t *testing.T) {
	dir := t.TempDir()
	deps := &Deps{
		// errorTgClient fails the test's expectation if a download is attempted:
		// the label would then be the plain "[document]" fallback.
		API: errorTgClient("download must not be attempted"),
		Media: config.MediaConfig{
			Download:      []string{"document"},
			Directory:     dir,
			MaxFileSizeMB: 1,
		},
	}
	msg := &tg.Message{ID: 7, Media: &tg.MessageMediaDocument{Document: &tg.Document{
		ID:   1,
		Size: 5 << 20,
		Attributes: []tg.DocumentAttributeClass{
			&tg.DocumentAttributeFilename{FileName: "big.zip"},
		},
	}}}

	got := formatMedia(context.Background(), deps, downloader.NewDownloader(), msg, &tg.InputPeerUser{UserID: 1})
	if !strings.Contains(got, "not downloaded") {
		t.Errorf("formatMedia() = %q, want a 'not downloaded' label", got)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("media directory should stay empty, has %d entries", len(entries))
	}
}

func TestDownloadDocument_ReusesCompleteFile(t *testing.T) {
	dir := t.TempDir()
	body := []byte("already here")
	path := filepath.Join(dir, "u1_7.pdf")
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	deps := &Deps{
		API:   errorTgClient("download must not be attempted"),
		Media: config.MediaConfig{Download: []string{"document"}, Directory: dir},
	}
	doc := &tg.Document{
		ID:   1,
		Size: int64(len(body)),
		Attributes: []tg.DocumentAttributeClass{
			&tg.DocumentAttributeFilename{FileName: "paper.pdf"},
		},
	}

	got, err := downloadDocument(context.Background(), deps, downloader.NewDownloader(), doc, "u1", 7)
	if err != nil {
		t.Fatalf("downloadDocument() error = %v, want reuse of existing file", err)
	}
	if got != path {
		t.Errorf("path = %q, want %q", got, path)
	}
}

func TestMaxFileSizeBytes_Default(t *testing.T) {
	var m config.MediaConfig
	if got, want := m.MaxFileSizeBytes(), int64(config.DefaultMaxFileSizeMB)<<20; got != want {
		t.Errorf("MaxFileSizeBytes() = %d, want %d", got, want)
	}
}
