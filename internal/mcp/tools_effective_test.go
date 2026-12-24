package mcp

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const effectiveDeviceBody = `{"builds":true,"sync_code":null,"items":[{"snippet":"web","type":"RULE","priority":10,` +
	`"position":"PREPEND","source":"template","templates":[],"status":"applied","reasons":[],"shadowed_by":[],` +
	`"variables":[],"content":"{\"description\":\"<b>x</b>\"}","content_resolved":null}],"variables":[],"issues":[],` +
	`"warnings":[],"software":null,"vpn_networks":[],"device":{"name":"fw1","status":"ENABLED"}}`

const effectiveTypesBody = `{"schema":1,"types":[` +
	`{"type":"RULE","label":"Rule","summary":[{"key":"action","label":"Action"}],"fields":[{"key":"action","type":"string","meaning":"What happens.","opnsense":null,"default":{"kind":"required"}}],"examples":[{"id":"e"}]},` +
	`{"type":"CRON","label":"Cron","summary":[],"fields":[]}]}`

func effectiveClient(t *testing.T, paths *[]string) *mcp.ClientSession {
	t.Helper()
	return handlerClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*paths = append(*paths, r.URL.EscapedPath()+"?"+r.URL.RawQuery)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1/snippet-types":
			_, _ = io.WriteString(w, effectiveTypesBody)
		case strings.HasSuffix(r.URL.Path, "/effective"):
			_, _ = io.WriteString(w, effectiveDeviceBody)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func TestEffectiveToolsReturnTheBodyAsSent(t *testing.T) {
	var paths []string
	cs := effectiveClient(t, &paths)
	for _, tc := range []struct{ tool, args, path string }{
		{"ndcli.device.effective", `{"device":"fw1","include_inactive":true}`, "/api/v1/organizations/acme/devices/fw1/effective?include_inactive=true"},
		{"ndcli.ou.effective", `{"ou":"edge","page":2,"per_page":5}`, "/api/v1/organizations/acme/ous/edge/effective?page=2&per_page=5"},
		{"ndcli.template.effective", `{"template":"base"}`, "/api/v1/organizations/acme/templates/base/effective?"},
	} {
		paths = nil
		result, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tc.tool, Arguments: json.RawMessage(tc.args)})
		if err != nil {
			t.Fatal(err)
		}
		body := toolResultJSON(t, result)
		if strings.Contains(body, "<b>") {
			t.Errorf("%s: < reached the data block unescaped", tc.tool)
		}
		var resp struct {
			Success bool `json:"success"`
			Data    struct {
				Effective    json.RawMessage `json:"effective"`
				SnippetTypes json.RawMessage `json:"snippet_types"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(body), &resp); err != nil {
			t.Fatal(err)
		}
		var got, want interface{}
		_ = json.Unmarshal(resp.Data.Effective, &got)
		_ = json.Unmarshal([]byte(effectiveDeviceBody), &want)
		g, _ := json.Marshal(got)
		w, _ := json.Marshal(want)
		if !resp.Success || string(g) != string(w) || resp.Data.SnippetTypes != nil {
			t.Errorf("%s: %s", tc.tool, body)
		}
		if len(paths) != 1 || paths[0] != tc.path {
			t.Errorf("%s: requests %v", tc.tool, paths)
		}
	}
}

func TestEffectiveFieldMeaningsCoverTheResultsTypes(t *testing.T) {
	var paths []string
	cs := effectiveClient(t, &paths)
	resp := callTool(t, cs, "ndcli.device.effective", `{"device":"fw1","field_meanings":true}`)
	data, _ := json.Marshal(resp.Data)
	var got struct {
		SnippetTypes map[string]struct {
			Fields []struct {
				Meaning string `json:"meaning"`
			} `json:"fields"`
			Examples interface{} `json:"examples"`
		} `json:"snippet_types"`
	}
	_ = json.Unmarshal(data, &got)
	rule, ok := got.SnippetTypes["RULE"]
	if len(got.SnippetTypes) != 1 || !ok || len(rule.Fields) != 1 || rule.Fields[0].Meaning != "What happens." || rule.Examples != nil {
		t.Errorf("snippet_types = %s", data)
	}
}

func TestEffectiveToolsDeclareTheirArguments(t *testing.T) {
	for tool, want := range map[string][]string{
		"ndcli.device.effective":   {"organization", "device", "include_inactive", "field_meanings"},
		"ndcli.ou.effective":       {"organization", "ou", "include_inactive", "page", "per_page", "field_meanings"},
		"ndcli.template.effective": {"organization", "template", "field_meanings"},
	} {
		props, _ := registeredToolSchema(t, tool)["properties"].(map[string]any)
		for _, name := range want {
			if _, ok := props[name]; !ok {
				t.Errorf("%s: no %q in its schema", tool, name)
			}
		}
	}
}

func TestEffectiveFieldMeaningsKeepTheViewWhenTheCatalogueFails(t *testing.T) {
	cs := handlerClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/snippet-types" {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"code":"INTERNAL_ERROR","error":"down"}`)
			return
		}
		_, _ = io.WriteString(w, effectiveDeviceBody)
	}))
	resp := callTool(t, cs, "ndcli.device.effective", `{"device":"fw1","field_meanings":true}`)
	data, _ := resp.Data.(map[string]interface{})
	if !resp.Success || data["effective"] == nil || data["snippet_types"] != nil || data["snippet_types_error"] == "" {
		t.Errorf("result %+v", resp)
	}
}
