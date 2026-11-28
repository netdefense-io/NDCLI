package cli

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/netdefense-io/NDCLI/internal/service"
)

// The channel flags, old and new, are read into what the connect opens, and
// a mix that contradicts itself or a shell without a terminal is refused
// before a CONNECT task is created (#318).
func TestConnectChoice(t *testing.T) {
	const (
		browser = 1 << iota
		shell
		noWebadmin
		webadminOnly
	)
	for _, tc := range []struct {
		name          string
		flags         int
		port          int
		stdout, stdin bool
		refused       bool
		want          connectChannels
	}{
		{"no flags", 0, 0, true, true, false, connectChannels{}},
		{"no flags, no terminal", 0, 0, false, false, false, connectChannels{}},
		{"--shell", shell, 0, true, true, false, connectChannels{noWebadmin: true}},
		{"--shell, stdin piped", shell, 0, true, false, true, connectChannels{}},
		{"--shell, stdout redirected", shell, 0, false, true, true, connectChannels{}},
		{"--shell --webadmin-port", shell, 8443, true, true, true, connectChannels{}},
		{"--browser", browser, 0, false, false, false, connectChannels{webadminOnly: true, openBrowser: true}},
		{"--browser --webadmin-port", browser, 8443, false, false, false, connectChannels{webadminOnly: true, openBrowser: true}},
		{"--browser --shell", browser | shell, 0, true, true, false, connectChannels{openBrowser: true}},
		{"--browser --shell --webadmin-port", browser | shell, 8443, true, true, false, connectChannels{openBrowser: true}},
		{"--browser --shell, stdin piped", browser | shell, 0, true, false, true, connectChannels{}},
		{"--no-webadmin", noWebadmin, 0, true, true, false, connectChannels{noWebadmin: true}},
		{"--no-webadmin, stdin piped", noWebadmin, 0, true, false, true, connectChannels{}},
		{"--no-webadmin --webadmin-port", noWebadmin, 8443, true, true, false, connectChannels{noWebadmin: true}},
		{"--webadmin-only", webadminOnly, 0, false, false, false, connectChannels{webadminOnly: true}},
		{"--no-webadmin --shell", noWebadmin | shell, 0, true, true, false, connectChannels{noWebadmin: true}},
		{"--webadmin-only --browser", webadminOnly | browser, 0, true, true, false, connectChannels{webadminOnly: true, openBrowser: true}},
		{"--no-webadmin --browser", noWebadmin | browser, 0, true, true, true, connectChannels{}},
		{"--webadmin-only --shell", webadminOnly | shell, 0, true, true, true, connectChannels{}},
		{"--webadmin-only --no-webadmin", webadminOnly | noWebadmin, 0, true, true, true, connectChannels{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := connectChoice(tc.flags&browser != 0, tc.flags&shell != 0, tc.flags&noWebadmin != 0, tc.flags&webadminOnly != 0, tc.port, tc.stdout, tc.stdin)
			var svcErr *service.Error
			if tc.refused != (err != nil) || (err != nil && (!errors.As(err, &svcErr) || svcErr.Code != service.CodeInvalidInput)) {
				t.Fatalf("connectChoice() = %v, want refused=%v with INVALID_INPUT", err, tc.refused)
			}
			if got != tc.want {
				t.Errorf("connectChoice() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// A refused connect sends nothing, and the old flags still parse, hidden
// from help.
func TestDeviceConnectRefusesBeforeAnyRequest(t *testing.T) {
	cmd := findCommand(t, "device", "connect")
	for _, name := range []string{"no-webadmin", "webadmin-only"} {
		if f := cmd.Flags().Lookup(name); f == nil || !f.Hidden || f.Deprecated == "" {
			t.Errorf("--%s: %+v, want a hidden, deprecated flag", name, f)
		}
	}
	orig := connectTerminals
	connectTerminals = func() (bool, bool) { return true, true }
	t.Cleanup(func() { connectTerminals = orig })
	for _, flags := range [][]string{{"shell"}, {"no-webadmin", "browser"}, {"webadmin-only", "shell"}, {"shell", "webadmin-port"}} {
		t.Run(strings.Join(flags, " "), func(t *testing.T) {
			if len(flags) == 1 {
				connectTerminals = func() (bool, bool) { return true, false }
				t.Cleanup(func() { connectTerminals = func() (bool, bool) { return true, true } })
			}
			for _, name := range flags {
				value := "true"
				if name == "webadmin-port" {
					value = "8443"
				}
				if err := cmd.Flags().Set(name, value); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					f := cmd.Flags().Lookup(name)
					_ = f.Value.Set(f.DefValue)
					f.Changed = false
				})
			}
			var runErr error
			runStreams(t, func(w http.ResponseWriter, r *http.Request) {
				t.Errorf("a refused connect sent %s %s", r.Method, r.URL.Path)
			}, "table", "", func() error {
				runErr = runDeviceConnect(cmd, []string{"fw01"})
				return nil
			})
			if runErr == nil {
				t.Errorf("device connect --%s was not refused", strings.Join(flags, " --"))
			}
		})
	}
}

// The channels reach the relay client as chosen.
func TestConnectClientConfigChannels(t *testing.T) {
	for _, ch := range []connectChannels{{}, {noWebadmin: true}, {webadminOnly: true, openBrowser: true}, {openBrowser: true}, {webadminOnly: true}} {
		cfg := connectClientConfig("s", 0, ch, nil, true, true)
		if cfg.WebAdminEnabled == ch.noWebadmin || cfg.WebAdminOnly != ch.webadminOnly || cfg.OpenBrowser != ch.openBrowser {
			t.Errorf("%+v: WebAdminEnabled %v, WebAdminOnly %v, OpenBrowser %v", ch, cfg.WebAdminEnabled, cfg.WebAdminOnly, cfg.OpenBrowser)
		}
	}
}

// The shell decision reaches the relay client from the same terminal reads
// the refusal judged.
func TestConnectClientConfigCarriesTheTerminals(t *testing.T) {
	for _, tc := range []struct{ stdout, stdin bool }{{true, true}, {true, false}, {false, true}, {false, false}} {
		cfg := connectClientConfig("s", 0, connectChannels{}, nil, tc.stdout, tc.stdin)
		if cfg.IsTTY != tc.stdout || cfg.StdinIsTTY != tc.stdin {
			t.Errorf("stdout %v stdin %v: IsTTY = %v, StdinIsTTY = %v", tc.stdout, tc.stdin, cfg.IsTTY, cfg.StdinIsTTY)
		}
	}
}
