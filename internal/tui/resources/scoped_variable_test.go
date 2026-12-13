package resources

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/netdefense-io/NDCLI/internal/api"
	"github.com/netdefense-io/NDCLI/internal/auth"
	"github.com/netdefense-io/NDCLI/internal/service"
)

// TestScopedVarResource_ValueFieldsAreMasked guards the new-variable and
// edit forms against showing a typed value in clear text on screen — a
// variable's value can be an AUTH_SERVER's ldap_bindpw secret reference
// target, or an override of one, and the CLI/MCP surfaces already refuse
// to let a secret value travel unmasked. The TUI is a third input path
// for the same value and must not be the one place it leaks.
func TestScopedVarResource_ValueFieldsAreMasked(t *testing.T) {
	for _, action := range (ScopedVarResource{}).Actions() {
		if action.Key != "n" && action.Key != "e" {
			continue
		}
		found := false
		for _, field := range action.Form {
			if field.Key != "value" {
				continue
			}
			found = true
			if !field.Mask {
				t.Errorf("action %q value field is not masked", action.Key)
			}
		}
		if !found {
			t.Errorf("action %q has no value field", action.Key)
		}
	}
}

// Deleting an org variable that has overrides is refused with 409
// HAS_DEPENDENCIES; the error must name the overrides, led by the count so the
// status bar's cut falls on the end of the list.
func TestScopedVarDeleteRefusalNamesTheOverrides(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		_, _ = io.WriteString(w, `{"error":"Cannot delete variable 'region' while scope overrides exist","code":"HAS_DEPENDENCIES",`+
			`"blocking_resources":["OU 'branch'","device 'fw01'"],"count":12}`)
	}))
	defer srv.Close()
	svc := service.New(api.NewClient(srv.URL, false, auth.NewStaticTokenProvider("ndpat_test")), nil, nil)

	_, err := (ScopedVarResource{Scope: service.VarScopeOrg}).Execute(context.Background(), svc, "acme", "region", "x", nil)
	if err == nil {
		t.Fatal("want the refusal as an error")
	}
	if want := "delete blocked by 12 override(s): OU 'branch', device 'fw01'"; err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
	if got := api.GetErrorCode(err); got != "HAS_DEPENDENCIES" {
		t.Errorf("code = %q, want HAS_DEPENDENCIES kept", got)
	}
}

// A refusal that lists nothing comes through as the server sent it.
func TestScopedVarDeleteRefusalWithoutAListIsUnchanged(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		_, _ = io.WriteString(w, `{"error":"Variable has overrides","code":"HAS_DEPENDENCIES"}`)
	}))
	defer srv.Close()
	svc := service.New(api.NewClient(srv.URL, false, auth.NewStaticTokenProvider("ndpat_test")), nil, nil)

	_, err := (ScopedVarResource{Scope: service.VarScopeOrg}).Execute(context.Background(), svc, "acme", "region", "x", nil)
	if err == nil || err.Error() != "Variable has overrides" {
		t.Errorf("err = %v, want the server's message", err)
	}
}
