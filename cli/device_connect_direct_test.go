package cli

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/netdefense-io/NDCLI/internal/api"
	"github.com/netdefense-io/NDCLI/internal/config"
	"github.com/netdefense-io/NDCLI/internal/service"
)

// directInfo is a direct-peer preflight answer sealed to the shared test
// vector's device key.
const directInfo = `{"transport":"direct-peer","reason":"org_setting","org_transport":"direct-peer","read_only":false,
	"device":{"uuid":"3f2b8c1e-6a4d-4e0b-9c57-d1a2b3c4e5f6","pubkey":"GNYj+6IySqyqrU9AAhGW4DqyIfBRDzEKgc8THotleiE=","agent_version":"1.32.0"},
	"protocol":1,"relay":{"id":"eu","hostname":"relay-eu.example.net","relay_port":443,"stun_port":3478},"expires_at":1794700800}`

// helloCompanion installs, beside the test binary, a companion that says
// hello as one of this release and does nothing else: enough for the check
// device connect makes before it asks for a direct-peer session.
func helloCompanion(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in companion is a shell script")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	path := filepath.Join(filepath.Dir(exe), "netdefense-connect")
	script := "#!/bin/sh\necho '{\"event\":\"hello\",\"version\":\"" + config.Version + "\",\"protocol\":1}' >&2\ncat >/dev/null\n"
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(path) })
}

// A direct-peer connect that ends without the user's interrupt reports why,
// although handing the signals back before the cancel also ends its context.
// An interrupt is still reported as one.
func TestDeviceConnectReportsWhyADirectPeerConnectEnded(t *testing.T) {
	helloCompanion(t)
	for _, tc := range []struct {
		name      string
		interrupt bool
		want      string
	}{
		{"the session ended before it was joined", false, "no client connected in time"},
		{"the user interrupted", true, "connect interrupted"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			cancels := 0
			interrupt, stop := context.WithCancel(context.Background())
			defer stop()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case strings.HasSuffix(r.URL.Path, "/connect-info"):
					_, _ = io.WriteString(w, directInfo)
				case r.Method == http.MethodPost:
					w.WriteHeader(http.StatusAccepted)
					_, _ = io.WriteString(w, `{"task":"tQSd9RCV","status":"PENDING","transport":"direct-peer"}`)
				case r.Method == http.MethodPut:
					mu.Lock()
					cancels++
					mu.Unlock()
					_, _ = io.WriteString(w, `{"outcome":"CANCELED"}`)
				case tc.interrupt:
					stop()
					_, _ = io.WriteString(w, `{"task":"tQSd9RCV","status":"PENDING","transport":"direct-peer","session":"pending"}`)
				default:
					_, _ = io.WriteString(w, `{"status":"COMPLETED","transport":"direct-peer","session":"ended","message":"Remote session ended: no client connected in time"}`)
				}
			}))
			defer srv.Close()

			origAPI, origSvc, origOrg, origTerms, origSignals := apiClient, svc, orgName, connectTerminals, connectSignalContext
			t.Cleanup(func() {
				apiClient, svc, orgName, connectTerminals, connectSignalContext = origAPI, origSvc, origOrg, origTerms, origSignals
			})
			apiClient = api.NewClient(srv.URL, false, &noopAuthProvider{})
			svc = service.New(apiClient, nil, nil)
			orgName = "acme"
			connectTerminals = func() (bool, bool) { return true, true }
			connectSignalContext = func() (context.Context, context.CancelFunc) { return context.WithCancel(interrupt) }

			cmd := findCommand(t, "device", "connect")
			err := runDeviceConnect(cmd, []string{"fw-01"})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want one with %q", err, tc.want)
			}
			mu.Lock()
			defer mu.Unlock()
			if cancels != 1 {
				t.Errorf("%d cancels, want 1", cancels)
			}
		})
	}
}
