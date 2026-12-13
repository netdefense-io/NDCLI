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

// An organization with active OUs is refused: the error is NDManager's, and the
// OUs it names are data.
func TestHandleOrgDelete_RefusedWhileOUsExist(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.Path != "/api/v1/organizations/acme" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		_, _ = io.WriteString(w, `{"error":"Cannot delete organization with active OUs. Please delete these OUs first:",`+
			`"code":"HAS_DEPENDENCIES","blocking_resources":["branch","hq"],"count":2}`)
	}))
	defer srv.Close()
	s := newStaticAuthTestServerWithAPI(t, srv, "acme")

	result, err := s.handleOrgDelete(context.Background(), &mcp.CallToolRequest{
		Params: &mcp.CallToolParamsRaw{Arguments: json.RawMessage(`{"name":"acme","confirm":true}`)},
	})
	if err != nil {
		t.Fatalf("unexpected transport error: %v", err)
	}
	var resp struct {
		Success bool `json:"success"`
		Data    struct {
			BlockingResources []string `json:"blocking_resources"`
			BlockingCount     int      `json:"blocking_count"`
		} `json:"data"`
		Error *ErrorInfo `json:"error"`
	}
	decodeToolResult(t, result, &resp)
	if resp.Success || resp.Error == nil {
		t.Fatal("expected the delete to be refused")
	}
	if resp.Error.Code != "HAS_DEPENDENCIES" || resp.Error.Message != "Cannot delete organization with active OUs. Please delete these OUs first:" {
		t.Errorf("error = %+v", resp.Error)
	}
	if len(resp.Data.BlockingResources) != 2 || resp.Data.BlockingResources[1] != "hq" || resp.Data.BlockingCount != 2 {
		t.Errorf("data = %+v", resp.Data)
	}
}
