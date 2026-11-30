package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestOrgDeleteSendsConfirm: NDManager refuses DELETE /organizations/{org}
// unless the confirm query parameter repeats the name, so the name must reach
// it intact however it is spelled.
func TestOrgDeleteSendsConfirm(t *testing.T) {
	for _, tc := range []struct {
		name, path, rawQuery string
	}{
		{"acme", "/api/v1/organizations/acme", "confirm=acme"},
		{"acme & co+1", "/api/v1/organizations/acme & co+1", "confirm=acme+%26+co%2B1"},
		{"a#b?c", "/api/v1/organizations/a#b?c", "confirm=a%23b%3Fc"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls int
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.Method != http.MethodDelete || r.URL.Path != tc.path {
					t.Errorf("request = %s %s, want DELETE %s", r.Method, r.URL.Path, tc.path)
				}
				if r.URL.RawQuery != tc.rawQuery {
					t.Errorf("query = %q, want %q", r.URL.RawQuery, tc.rawQuery)
				}
				if got := r.URL.Query().Get("confirm"); got != tc.name {
					t.Errorf("confirm = %q, want %q", got, tc.name)
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			defer srv.Close()

			if err := newTestService(t, srv).OrgDelete(context.Background(), tc.name); err != nil {
				t.Fatalf("OrgDelete: %v", err)
			}
			if calls != 1 {
				t.Fatalf("server saw %d requests, want 1", calls)
			}
		})
	}
}
