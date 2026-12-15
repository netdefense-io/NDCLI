package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A "." or ".." path segment is refused before any request goes out, on every
// request path; a name that only contains a dot goes through.
func TestDotPathSegmentsAreRefused(t *testing.T) {
	var hits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, r.URL.EscapedPath())
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{}`)
	}))
	t.Cleanup(srv.Close)
	c := NewClient(srv.URL, false, nil)
	ctx := context.Background()
	open := func() (io.ReadCloser, int64, error) { return io.NopCloser(strings.NewReader("x")), 1, nil }

	for _, tc := range []struct {
		name string
		send func(path string) (*http.Response, error)
	}{
		{"get", func(p string) (*http.Response, error) { return c.Get(ctx, p, nil) }},
		{"delete", func(p string) (*http.Response, error) { return c.Delete(ctx, p) }},
		{"post raw", func(p string) (*http.Response, error) { return c.PostRaw(ctx, p, nil, open, "text/plain") }},
		{"get stream", func(p string) (*http.Response, error) { return c.GetStream(ctx, p) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, p := range []string{"/api/v1/organizations/acme/ous/..", "/api/v1/organizations/./ous", "/api/v1/organizations/acme/devices/../x?y=1"} {
				hits = nil
				resp, err := tc.send(p)
				if err == nil {
					_ = resp.Body.Close()
					t.Fatalf("%s: want a refusal", p)
				}
				if GetErrorCode(err) != "INVALID_PATH_SEGMENT" {
					t.Errorf("%s: code = %q, want INVALID_PATH_SEGMENT", p, GetErrorCode(err))
				}
				if len(hits) != 0 {
					t.Errorf("%s: request sent: %v", p, hits)
				}
			}
			hits = nil
			resp, err := tc.send("/api/v1/organizations/acme/devices/fw.example?q=..")
			if err != nil {
				t.Fatalf("dotted name: %v", err)
			}
			_ = resp.Body.Close()
			if len(hits) != 1 || hits[0] != "/api/v1/organizations/acme/devices/fw.example" {
				t.Errorf("dotted name: requests = %v", hits)
			}
		})
	}
}
