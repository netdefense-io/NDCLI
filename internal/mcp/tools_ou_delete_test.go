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

// An OU with active devices is refused: the result is an error carrying
// NDManager's sentence, and the devices it names are data.
func TestHandleOUDelete_RefusedWhileDevicesActive(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.Path != "/api/v1/organizations/acme/ous/branch" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		_, _ = io.WriteString(w, `{"error":"Cannot delete OU with active devices. Remove these devices from OU before deletion:",`+
			`"code":"HAS_DEPENDENCIES","blocking_resources":["fw-1","fw-2"],"count":2}`)
	}))
	defer srv.Close()
	s := newStaticAuthTestServerWithAPI(t, srv, "acme")

	result, err := s.handleOUDelete(context.Background(), &mcp.CallToolRequest{
		Params: &mcp.CallToolParamsRaw{Arguments: json.RawMessage(`{"ou":"branch","confirm":true}`)},
	})
	if err != nil {
		t.Fatalf("unexpected transport error: %v", err)
	}
	if !result.IsError {
		t.Error("expected isError on a refused delete")
	}
	var resp struct {
		Success bool                   `json:"success"`
		Data    map[string]interface{} `json:"data"`
		Error   *ErrorInfo             `json:"error"`
	}
	decodeToolResult(t, result, &resp)
	if resp.Success || resp.Error == nil {
		t.Fatal("expected the delete to be refused")
	}
	if resp.Error.Code != "HAS_DEPENDENCIES" || resp.Error.Message != "Cannot delete OU with active devices. Remove these devices from OU before deletion:" {
		t.Errorf("error = %+v", resp.Error)
	}
	devices, _ := resp.Data["blocking_devices"].([]interface{})
	if len(devices) != 2 || devices[0] != "fw-1" || devices[1] != "fw-2" || resp.Data["blocking_count"] != float64(2) {
		t.Errorf("data = %+v", resp.Data)
	}
	if _, ok := resp.Data["action"]; ok {
		t.Errorf("a refusal carries no action: %+v", resp.Data)
	}
}
