package pathfinder

import (
	"bytes"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// stubOpenURL stands in for the browser for the rest of the test and returns
// the links it was asked to open.
func stubOpenURL(t *testing.T, open func(string) error) func() []string {
	t.Helper()
	var mu sync.Mutex
	var opened []string
	orig := openURL
	openURL = func(url string) error {
		mu.Lock()
		opened = append(opened, url)
		mu.Unlock()
		return open(url)
	}
	t.Cleanup(func() { openURL = orig })
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), opened...)
	}
}

// runTunnelSession runs an interactive direct-peer session with no terminal
// until the device ends it, and returns the link it printed.
func runTunnelSession(t *testing.T, openBrowser bool) string {
	t.Helper()
	installCompanion(t, scenario{"end": "peer_closed", "end_after_ms": 1500})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	c, err := NewClient(ClientConfig{
		Direct:           directSession(),
		WebAdminEnabled:  true,
		WebAdminListener: listener,
		OpenBrowser:      openBrowser,
	})
	if err != nil {
		t.Fatal(err)
	}
	link := make(linkWriter, 1)
	c.linkOut = link
	if err := c.ConnectContext(t.Context()); err != nil {
		t.Fatalf("ConnectContext = %v", err)
	}
	select {
	case u := <-link:
		return u
	default:
		t.Fatal("no tunnel link printed")
		return ""
	}
}

// With --browser the printed link is opened once, and the tunnel already
// answers it when the browser is started.
func TestBrowserOpensThePrintedLinkOnceTheTunnelListens(t *testing.T) {
	t.Setenv("DISPLAY", ":0") // the headless check reads the real environment
	answered := make(chan int, 1)
	opened := stubOpenURL(t, func(url string) error {
		resp, err := (&http.Client{Timeout: 5 * time.Second}).Get(url)
		if err != nil {
			answered <- 0
			return nil
		}
		_ = resp.Body.Close()
		answered <- resp.StatusCode
		return nil
	})
	link := runTunnelSession(t, true)
	got := opened()
	if len(got) != 1 || got[0] != link {
		t.Fatalf("opened %q, want the printed link %q once", got, link)
	}
	if !strings.Contains(link, "?"+tokenParam+"=") {
		t.Errorf("link %q carries no token", link)
	}
	if code := <-answered; code != http.StatusOK {
		t.Errorf("the tunnel answered the opened link with %d, want 200", code)
	}
}

// Without --browser nothing is opened.
func TestNoBrowserIsOpenedWithoutTheFlag(t *testing.T) {
	t.Setenv("DISPLAY", ":0")
	opened := stubOpenURL(t, func(string) error { return nil })
	runTunnelSession(t, false)
	if got := opened(); len(got) != 0 {
		t.Errorf("opened %q without --browser", got)
	}
}

// On Linux with no display the opener is not started, and stderr says so.
func TestNoBrowserIsOpenedWithoutADisplay(t *testing.T) {
	opened := stubOpenURL(t, func(string) error { return nil })
	env := map[string]string{}
	getenv := func(k string) string { return env[k] }

	var stderr bytes.Buffer
	openWebAdmin(&stderr, "http://127.0.0.1:1/?ndcli=x", "linux", getenv)
	if got := opened(); len(got) != 0 {
		t.Errorf("opened %q with no display", got)
	}
	if got, want := stderr.String(), "No display to open a browser on; open the WebAdmin link above.\n"; got != want {
		t.Errorf("stderr = %q, want %q", got, want)
	}

	for _, k := range []string{"DISPLAY", "WAYLAND_DISPLAY"} {
		env = map[string]string{k: ":0"}
		stderr.Reset()
		openWebAdmin(&stderr, "http://127.0.0.1:1/?ndcli=x", "linux", getenv)
		if stderr.Len() != 0 {
			t.Errorf("%s set: stderr = %q", k, stderr.String())
		}
	}
	env = map[string]string{}
	openWebAdmin(&stderr, "http://127.0.0.1:1/?ndcli=x", "darwin", getenv)
	if got := opened(); len(got) != 3 {
		t.Errorf("opened %d times, want 3 (two displays, and darwin needs none)", len(got))
	}
}

// Over SSH with no forwarded display the opener is not started on any
// platform: a browser on the machine's own screen would spend the token.
func TestNoBrowserIsOpenedOverSSHWithoutADisplay(t *testing.T) {
	opened := stubOpenURL(t, func(string) error { return nil })
	for _, goos := range []string{"darwin", "windows", "linux"} {
		var stderr bytes.Buffer
		openWebAdmin(&stderr, "http://127.0.0.1:1/?ndcli=x", goos, func(k string) string {
			if k == "SSH_CONNECTION" {
				return "10.0.0.2 50000 10.0.0.1 22"
			}
			return ""
		})
		if !strings.HasPrefix(stderr.String(), "No display") {
			t.Errorf("%s over SSH: stderr = %q", goos, stderr.String())
		}
	}
	openWebAdmin(&bytes.Buffer{}, "http://127.0.0.1:1/?ndcli=x", "darwin", func(k string) string {
		return map[string]string{"SSH_CONNECTION": "x", "DISPLAY": "localhost:10.0"}[k]
	})
	if got := opened(); len(got) != 1 {
		t.Errorf("opened %d times, want once (SSH with a forwarded display)", len(got))
	}
}

// An opener that does not start leaves one line on stderr.
func TestAnOpenerThatFailsIsReported(t *testing.T) {
	stubOpenURL(t, func(string) error { return errors.New("exec: \"xdg-open\": executable file not found in $PATH") })
	var stderr bytes.Buffer
	openWebAdmin(&stderr, "http://127.0.0.1:1/?ndcli=x", "linux", func(string) string { return ":0" })
	want := "Could not open a browser (exec: \"xdg-open\": executable file not found in $PATH); open the WebAdmin link above.\n"
	if got := stderr.String(); got != want {
		t.Errorf("stderr = %q, want %q", got, want)
	}
}
