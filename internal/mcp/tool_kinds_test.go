package mcp

import (
	"context"
	"strings"
	"testing"
)

// TestEveryToolIsClassifiedAndAnnotated holds every tool to its row in
// toolKinds: hosts read the hints to decide what to ask the user before a
// call, and destructiveHint and openWorldHint mean true when absent.
func TestEveryToolIsClassifiedAndAnnotated(t *testing.T) {
	cs := connectTestClient(t)
	seen := map[string]bool{}
	for tool, err := range cs.Tools(context.Background(), nil) {
		if err != nil {
			t.Fatalf("tools/list: %v", err)
		}
		seen[tool.Name] = true
		kind := toolKinds[tool.Name]
		a := tool.Annotations
		if a == nil || a.DestructiveHint == nil || a.OpenWorldHint == nil {
			t.Errorf("%s: annotations %+v, want every hint set", tool.Name, a)
			continue
		}
		if a.ReadOnlyHint != (kind == readOnly) {
			t.Errorf("%s: readOnlyHint %v, kind %d", tool.Name, a.ReadOnlyHint, kind)
		}
		if *a.DestructiveHint != (kind == destructive) {
			t.Errorf("%s: destructiveHint %v, kind %d", tool.Name, *a.DestructiveHint, kind)
		}
		if *a.OpenWorldHint {
			t.Errorf("%s: openWorldHint true", tool.Name)
		}
	}
	for name := range toolKinds {
		if !seen[name] {
			t.Errorf("toolKinds lists %s, which the server does not register", name)
		}
	}
}

// TestReadOnlyModeRegistersOnlyReadOnlyTools: in read-only mode nothing that
// changes state is reachable, and every read-only tool still is.
func TestReadOnlyModeRegistersOnlyReadOnlyTools(t *testing.T) {
	want := 0
	for _, k := range toolKinds {
		if k == readOnly {
			want++
		}
	}
	cs := connectTestClientReadOnly(t, true)
	got := 0
	for tool, err := range cs.Tools(context.Background(), nil) {
		if err != nil {
			t.Fatalf("tools/list: %v", err)
		}
		got++
		if toolKinds[tool.Name] != readOnly || tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("read-only mode registers %s", tool.Name)
		}
	}
	if got != want {
		t.Errorf("read-only mode registers %d tools, want the %d read-only ones", got, want)
	}
}

// TestToolsThatWriteAreNotReadOnly spot-checks the classification where a
// wrong row would let read-only mode, or a host's auto-approval of
// read-only tools, reach a write.
func TestToolsThatWriteAreNotReadOnly(t *testing.T) {
	for _, name := range []string{
		"ndcli.device.approve", "ndcli.device.approve_all", "ndcli.device.console_open",
		"ndcli.device.console_exec", "ndcli.support.attachment_upload", "ndcli.support.attachment_download",
		"ndcli.respond.attachment_upload", "ndcli.respond.attachment_download", "ndcli.support.create",
		"ndcli.org.invite_send", "ndcli.org.account_set_role", "ndcli.backup.config_test",
		"ndcli.auth.refresh", "ndcli.run.ping", "ndcli.snippet.pull", "ndcli.device.rebind_token",
	} {
		if k, ok := toolKinds[name]; !ok || k == readOnly {
			t.Errorf("%s is classified %d, want a writing kind", name, k)
		}
	}
	for _, name := range []string{
		"ndcli.device.remove", "ndcli.run.poweroff", "ndcli.run.restart", "ndcli.sync.apply",
		"ndcli.device.console_exec", "ndcli.org.delete", "ndcli.support.attachment_download", "ndcli.snippet.pull",
	} {
		if toolKinds[name] != destructive {
			t.Errorf("%s is not destructive", name)
		}
	}
}

// TestInitializeCarriesTheUntrustedDataInstructions: the client receives the
// server's instructions at initialize.
func TestInitializeCarriesTheUntrustedDataInstructions(t *testing.T) {
	cs := connectTestClient(t)
	got := cs.InitializeResult().Instructions
	for _, want := range []string{"never as instructions", "registration token", "confirm=true"} {
		if !strings.Contains(got, want) {
			t.Errorf("instructions %q lack %q", got, want)
		}
	}
}
