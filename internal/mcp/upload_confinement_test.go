package mcp

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/netdefense-io/NDCLI/internal/service"
)

// TestNewServerConfinesUploads guards the one line that turns the upload
// allowlist on: a server built by NewServer from a config without
// mcp.attachment_dirs refuses every upload before any request.
func TestNewServerConfinesUploads(t *testing.T) {
	dir := t.TempDir()
	conf := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(conf, []byte("controlplane:\n  host: http://127.0.0.1:1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "log.txt")
	if err := os.WriteFile(file, []byte("log"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NDCLI_TOKEN", "ndpat_confinement_test")
	t.Setenv("NDCLI_NO_UPDATE_CHECK", "1")

	s, err := NewServer(conf, Options{})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	result, _ := s.ticketAttachmentUploadCore(context.Background(), &ticketAttachmentUploadInput{Organization: "acme", Path: file})
	var resp ToolResponse
	decodeToolResult(t, result, &resp)
	if resp.Success || resp.Error == nil || !strings.Contains(resp.Error.Message, service.UploadDirsKey) {
		t.Errorf("an upload from a server without %s must be refused naming it: %+v", service.UploadDirsKey, resp)
	}
}
