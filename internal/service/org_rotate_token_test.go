package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/netdefense-io/NDCLI/internal/api"
)

func rotateTokenServer(t *testing.T, status int, body string) (*Service, *http.Request) {
	t.Helper()
	seen := &http.Request{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*seen = *r.Clone(context.Background())
		_, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return newTestService(t, srv), seen
}

func TestOrgRotateTokenPostsWithTheConfirmation(t *testing.T) {
	svc, seen := rotateTokenServer(t, http.StatusOK, `{"token":"0f8c2a4e-6b1d-4e3a-9c7f-2d5b8a1e4c60"}`)
	got, err := svc.OrgRotateToken(context.Background(), "acme corp")
	if err != nil {
		t.Fatal(err)
	}
	if got != "0f8c2a4e-6b1d-4e3a-9c7f-2d5b8a1e4c60" {
		t.Errorf("token %q", got)
	}
	if seen.Method != http.MethodPost || seen.URL.EscapedPath() != "/api/v1/organizations/acme%20corp/token/rotate" {
		t.Errorf("request %s %s", seen.Method, seen.URL.EscapedPath())
	}
	if c := seen.URL.Query().Get("confirm"); c != "acme corp" {
		t.Errorf("confirm %q", c)
	}
}

func TestOrgRotateTokenRefusesAnAnswerWithoutAToken(t *testing.T) {
	svc, _ := rotateTokenServer(t, http.StatusOK, `{}`)
	if _, err := svc.OrgRotateToken(context.Background(), "acme"); err == nil {
		t.Fatal("an answer without a token must be an error")
	}
}

func TestOrgRotateTokenKeepsTheServersRefusal(t *testing.T) {
	svc, _ := rotateTokenServer(t, http.StatusForbidden,
		`{"error":"This endpoint needs an interactive login; a personal access token cannot be used here","code":"INTERACTIVE_LOGIN_REQUIRED"}`)
	_, err := svc.OrgRotateToken(context.Background(), "acme")
	if err == nil {
		t.Fatal("want the refusal")
	}
	if code := api.GetErrorCode(err); code != "INTERACTIVE_LOGIN_REQUIRED" {
		t.Errorf("code %q", code)
	}
}
