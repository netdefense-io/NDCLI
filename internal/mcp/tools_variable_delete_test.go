package mcp

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// An org variable with overrides is refused: the error is NDManager's, and the
// overrides it names are data.
func TestHandleVariableDelete_RefusedWhileOverridesExist(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.Path != "/api/v1/organizations/acme/variables/region" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		_, _ = io.WriteString(w, `{"error":"Cannot delete variable 'region' while scope overrides exist","code":"HAS_DEPENDENCIES",`+
			`"blocking_resources":["OU 'branch'","device 'fw01'"],"count":12}`)
	}))
	defer srv.Close()
	s := newStaticAuthTestServerWithAPI(t, srv, "acme")

	result, err := s.handleVariableDelete(context.Background(), &mcp.CallToolRequest{
		Params: &mcp.CallToolParamsRaw{Arguments: json.RawMessage(`{"scope":"org","name":"region","confirm":true}`)},
	})
	if err != nil {
		t.Fatalf("unexpected transport error: %v", err)
	}
	var resp struct {
		Success bool `json:"success"`
		Data    struct {
			Overrides     []string `json:"overrides"`
			OverrideCount int      `json:"override_count"`
		} `json:"data"`
		Error *ErrorInfo `json:"error"`
	}
	decodeToolResult(t, result, &resp)
	if resp.Success || resp.Error == nil {
		t.Fatal("expected the delete to be refused")
	}
	if resp.Error.Code != "HAS_DEPENDENCIES" || resp.Error.Message != "Cannot delete variable 'region' while scope overrides exist" {
		t.Errorf("error = %+v", resp.Error)
	}
	if len(resp.Data.Overrides) != 2 || resp.Data.Overrides[1] != "device 'fw01'" || resp.Data.OverrideCount != 12 {
		t.Errorf("data = %+v", resp.Data)
	}
}

// The preview makes no request: whether overrides block the delete is
// NDManager's answer to the confirmed call.
func TestHandleVariableDelete_PreviewMakesNoRequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("a preview must not reach the API, got %s %s", r.Method, r.URL.Path)
	}))
	defer srv.Close()
	s := newStaticAuthTestServerWithAPI(t, srv, "acme")

	result, err := s.handleVariableDelete(context.Background(), &mcp.CallToolRequest{
		Params: &mcp.CallToolParamsRaw{Arguments: json.RawMessage(`{"scope":"org","name":"region"}`)},
	})
	if err != nil {
		t.Fatalf("unexpected transport error: %v", err)
	}
	var resp ToolResponse
	decodeToolResult(t, result, &resp)
	if !resp.Success {
		t.Fatalf("expected a preview, got %+v", resp.Error)
	}
}
