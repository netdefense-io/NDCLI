package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The org and device routes carry each name path-escaped, so a name with a
// path or query character stays one segment of the route it was meant for.
func TestOrgRoutesEscapeTheNames(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Method + " " + r.URL.EscapedPath()
		if r.URL.RawQuery != "" {
			got += "?" + r.URL.RawQuery
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"error":"not found","code":"NOT_FOUND"}`)
	}))
	t.Cleanup(srv.Close)
	s := newTestService(t, srv)
	ctx := context.Background()
	const (
		org   = "ac me"
		name  = "a/b?c#d%e"
		other = "x/../y"
		email = "user+tag#1@example.com"
		base  = "/api/v1/organizations/ac%20me"
		esc   = "a%2Fb%3Fc%23d%25e"
		escO  = "x%2F..%2Fy"
	)
	for _, tc := range []struct {
		name string
		call func()
		want string
	}{
		{"org get", func() { _, _ = s.OrgGet(ctx, name) }, "GET /api/v1/organizations/" + esc},
		{"org quota", func() { _, _ = s.OrgQuota(ctx, name) }, "GET /api/v1/organizations/" + esc + "/quota"},
		{"invite revoke", func() { _ = s.OrgInviteRevoke(ctx, org, email) }, "DELETE " + base + "/invites/user+tag%231@example.com"},
		{"account enable", func() { _ = s.OrgAccountEnable(ctx, org, "a/b@example.com") }, "PUT " + base + "/accounts/a%2Fb@example.com/enable"},
		{"ou get", func() { _, _ = s.OUGet(ctx, org, name) }, "GET " + base + "/ous/" + esc},
		{"ou remove device", func() { _ = s.OURemoveDevice(ctx, org, name, other) }, "DELETE " + base + "/ous/" + esc + "/devices/" + escO},
		{"device get", func() { _, _ = s.DeviceGet(ctx, org, name) }, "GET " + base + "/devices/" + esc},
		{"device remove", func() { _ = s.DeviceRemove(ctx, org, name) }, "DELETE " + base + "/devices/" + esc},
		{"template remove snippet", func() { _ = s.TemplateRemoveSnippet(ctx, org, name, other) }, "DELETE " + base + "/templates/" + esc + "/snippets/" + escO},
		{"template remove policy", func() { _ = s.TemplateRemoveSoftwarePolicy(ctx, org, name, other) }, "DELETE " + base + "/templates/" + esc + "/software-policies/" + escO},
		{"snippet delete", func() { _ = s.SnippetDelete(ctx, org, name) }, "DELETE " + base + "/snippets/" + esc},
		{"snippet pull", func() { _, _ = s.SnippetPull(ctx, org, name, SnippetPullOpts{Name: "lan rule"}) }, "POST " + base + "/devices/" + esc + "/pull?name=lan+rule"},
		{"policy get", func() { _, _ = s.SoftwarePolicyGet(ctx, org, name) }, "GET " + base + "/software-policies/" + esc},
		{"backup status", func() { _, _ = s.BackupStatusGet(ctx, org, name) }, "GET " + base + "/devices/" + esc + "/backup"},
		{"task get", func() { _, _ = s.TaskGet(ctx, name) }, "GET /api/v1/tasks/" + esc},
		{"task cancel", func() { _, _ = s.TaskCancel(ctx, name) }, "PUT /api/v1/tasks/" + esc + "/cancel"},
		{"token revoke", func() { _ = s.TokenRevoke(ctx, name) }, "DELETE /api/v1/auth/tokens/" + esc},
		{"backup key remove", func() { _ = s.BackupEncryptionKeyRemove(ctx, org, name) }, "DELETE " + base + "/devices/" + esc + "/backup/encryption-key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got = ""
			tc.call()
			if got != tc.want {
				t.Errorf("request = %q, want %q", got, tc.want)
			}
		})
	}
}
