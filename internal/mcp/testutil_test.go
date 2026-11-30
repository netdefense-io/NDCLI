package mcp

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/netdefense-io/NDCLI/internal/api"
	"github.com/netdefense-io/NDCLI/internal/config"
	"github.com/netdefense-io/NDCLI/internal/service"
)

// fakeAuthProvider satisfies api.AuthProvider with a static token, mirroring
// the pattern used by internal/service's own test helpers.
type fakeAuthProvider struct{}

func (f *fakeAuthProvider) GetAccessToken() (string, error) { return "test-token", nil }
func (f *fakeAuthProvider) ForceRefresh() error             { return nil }

// newTestServer builds a *Server backed by a real *api.Client pointing at
// srv, with an unauthenticated (nil) auth manager and org as the configured
// default organization.
//
// Note: service.New requires a concrete *auth.Manager for its authMgr
// parameter, which can't be faked from this package (it wraps a real
// OAuth2/keyring stack). So the Service built here always fails
// RequireAuth(). Handlers that gate on RequireAuth() are tested for that
// gate directly (e.g. TestHandleConsoleList_RequiresAuth); the confirm-gate
// and business logic beneath RequireAuth is tested via the internal "core"
// methods the RequireAuth-gated handlers delegate to (createToken,
// runCommand, firmwareUpgrade, syncApply, ...), which take an already-parsed
// input and never call RequireAuth themselves. A test that needs to control the
// auth state goes through service.NewFromProvider instead, which takes any auth
// implementation (see newSessionServer).
func newTestServer(t *testing.T, srv *httptest.Server, org string) *Server {
	t.Helper()
	client := api.NewClient(srv.URL, false, &fakeAuthProvider{})
	cfg := &config.Config{}
	cfg.Organization.Name = org
	return &Server{
		svc:             service.New(client, nil, cfg),
		consoleSessions: newConsoleSessionManager(),
	}
}

// connectTestClient builds a *Server with every tool registered, wires it to
// an in-memory client via mcp.NewInMemoryTransports, and returns the
// connected client session — the real-protocol round trip both
// registeredToolNames (tool_registry_test.go) and registeredToolSchema
// (tools_snippet_types_test.go) drive, so the connection setup lives in one
// place. Both sides are closed via t.Cleanup.
func connectTestClient(t *testing.T) *mcp.ClientSession {
	t.Helper()
	return connectTestClientReadOnly(t, false)
}

// connectTestClientReadOnly is connectTestClient on a server built with the
// options and the read-only switch NewServer uses.
func connectTestClientReadOnly(t *testing.T, readOnly bool) *mcp.ClientSession {
	t.Helper()

	s := &Server{
		mcpServer: mcp.NewServer(&mcp.Implementation{Name: "ndcli", Version: config.Version},
			&mcp.ServerOptions{Instructions: serverInstructions}),
		readOnly: readOnly,
	}
	s.registerAll()

	ctx := context.Background()
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	ss, err := s.mcpServer.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	t.Cleanup(func() { ss.Close() })

	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).
		Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { cs.Close() })

	return cs
}

// decodeToolResult unmarshals the JSON text content of a CallToolResult into
// dst (typically *ToolResponse).
func decodeToolResult(t *testing.T, result *mcp.CallToolResult, dst interface{}) {
	t.Helper()
	if err := json.Unmarshal([]byte(toolResultJSON(t, result)), dst); err != nil {
		t.Fatalf("failed to decode tool result: %v", err)
	}
}

// toolResultJSON returns the response JSON of a tool result, checking the
// shape jsonResult gives every result: a header naming a tag, then the JSON
// between the tag's two delimiter lines.
func toolResultJSON(t *testing.T, result *mcp.CallToolResult) string {
	t.Helper()
	if result == nil || len(result.Content) != 2 {
		t.Fatalf("tool result %+v, want a header and a data block", result)
	}
	head, ok0 := result.Content[0].(*mcp.TextContent)
	body, ok1 := result.Content[1].(*mcp.TextContent)
	if !ok0 || !ok1 {
		t.Fatalf("content %T, %T, want two text blocks", result.Content[0], result.Content[1])
	}
	var h struct {
		Result string `json:"result"`
	}
	if err := json.Unmarshal([]byte(head.Text), &h); err != nil {
		t.Fatalf("header %q: %v", head.Text, err)
	}
	lines := strings.Split(body.Text, "\n")
	open, close := lines[0], lines[len(lines)-1]
	tag := strings.TrimSuffix(strings.TrimPrefix(open, "<"), ">")
	if !strings.HasPrefix(tag, "ndcli-data-") || close != "</"+tag+">" || !strings.Contains(h.Result, "tag "+tag+".") {
		t.Fatalf("data block %q does not match header %q", body.Text, head.Text)
	}
	return strings.Join(lines[1:len(lines)-1], "\n")
}

// approveEveryCall is a user who approves every gated call.
func approveEveryCall(context.Context, *mcp.CallToolRequest, string) (bool, error) { return true, nil }

// orgResourceJSON returns the JSON of an organization resource, checking that
// it sits between the delimiter lines of the tag its first line names.
func orgResourceJSON(t *testing.T, res *mcp.ReadResourceResult) string {
	t.Helper()
	if res == nil || len(res.Contents) != 1 {
		t.Fatalf("resource %+v, want one content", res)
	}
	lines := strings.Split(res.Contents[0].Text, "\n")
	if len(lines) < 4 {
		t.Fatalf("resource text %q", res.Contents[0].Text)
	}
	tag := strings.TrimSuffix(strings.TrimPrefix(lines[1], "<"), ">")
	if !strings.HasPrefix(tag, "ndcli-data-") || lines[len(lines)-1] != "</"+tag+">" || !strings.Contains(lines[0], "tag "+tag+".") {
		t.Fatalf("resource text %q is not a delimited block", res.Contents[0].Text)
	}
	return strings.Join(lines[2:len(lines)-1], "\n")
}
