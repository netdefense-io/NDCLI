package output

import (
	"bytes"
	"encoding/json"
	"sort"
	"strings"
	"testing"

	"github.com/fatih/color"

	"github.com/netdefense-io/NDCLI/internal/models"
)

// effectiveFixture is a device build that a SYNC refuses, with every status.
const effectiveFixture = `{
 "builds": false, "sync_code": "VARIABLE_CONFLICT",
 "device": {"name": "fw1", "status": "ENABLED"},
 "issues": [{"code": "VARIABLE_CONFLICT", "message": "two values", "snippets": ["web"], "variables": ["port"]}],
 "warnings": [{"code": "OU_VARIABLE_CONFLICT", "message": "unused", "snippets": [], "variables": ["x"]}],
 "items": [
  {"snippet": "web", "type": "RULE", "priority": 10, "position": "PREPEND", "source": "template",
   "templates": [{"name": "base", "via_ous": ["edge"]}], "status": "conflict",
   "reasons": [{"code": "VARIABLE_CONFLICT", "unblock": "define port once"}], "shadowed_by": [],
   "variables": [{"name": "port", "status": "conflict", "redacted": false, "shadowed": []}],
   "content": "{\"action\":\"pass\",\"interface\":\"lan\",\"protocol\":\"TCP\",\"source_net\":\"lan\",\"destination_net\":\"10.0.0.1\",\"destination_port\":\"${port}\",\"description\":\"Web [nd-template:base]\",\"uuid\":\"u-1\"}",
   "content_resolved": null},
  {"snippet": "late", "type": "RULE", "priority": 20, "position": "APPEND", "source": "vpn_auto_rule",
   "templates": [], "status": "applied", "reasons": [], "shadowed_by": [], "variables": [],
   "content": "{\"action\":\"block\",\"enabled\":\"0\",\"source_not\":\"1\",\"source_net\":\"lan\"}", "content_resolved": null},
  {"snippet": "dns", "type": "UNBOUND_HOST_OVERRIDE", "priority": 5, "position": null, "source": "template",
   "templates": [{"name": "base", "via_ous": []}], "status": "shadowed", "reasons": [{"code": "SINGLETON_LOWER_PRIORITY", "unblock": null}],
   "shadowed_by": ["dns2"], "variables": [],
   "content": "{\"hostname\":\"www\",\"domain\":\"exa\\rmple.com\",\"server\":\"a\\u001b[2Jb\"}", "content_resolved": null},
  {"snippet": "admin", "type": "USER", "priority": 1, "position": "PREPEND", "source": "template",
   "templates": [{"name": "base", "via_ous": ["edge"]}], "status": "blocked", "reasons": [{"code": "AGENT_TOO_OLD", "unblock": "upgrade the agent"}],
   "shadowed_by": [], "variables": [{"name": "pw", "status": "resolved", "value": "hunter2", "scope": "device", "scope_name": "fw1", "redacted": true, "shadowed": []}],
   "content": "{\"name\":\"admin\",\"password\":\"[REDACTED]\"}", "content_resolved": "{\"name\":\"admin\",\"password\":\"[REDACTED]\"}"}
 ],
 "variables": [
  {"name": "port", "status": "conflict", "value": null, "scope": null, "scope_name": null, "redacted": false,
   "shadowed": [{"scope": "ou", "scope_name": "edge", "value": "80"}, {"scope": "ou", "scope_name": "core", "value": "81"}], "used_by": ["web"]},
  {"name": "pw", "status": "resolved", "value": "hunter2", "scope": "device", "scope_name": "fw1", "redacted": true,
   "shadowed": [{"scope": "organization", "scope_name": "acme", "value": "hunter1"}], "used_by": ["admin"]}
 ],
 "software": null, "vpn_networks": ["corp"]
}`

func effectiveTestView(t *testing.T, details bool) *models.EffectiveView {
	t.Helper()
	var d models.DeviceEffective
	if err := json.Unmarshal([]byte(effectiveFixture), &d); err != nil {
		t.Fatal(err)
	}
	var raw models.DisplayJSON
	if err := json.Unmarshal([]byte(effectiveFixture), &raw); err != nil {
		t.Fatal(err)
	}
	ruleType := "Firewall > Rules: Action"
	return &models.EffectiveView{
		Device: &d, Raw: raw, Details: details,
		Catalogue: []models.SnippetTypeInfo{
			{Type: "RULE", Label: "Rule", Fields: []models.SnippetField{
				{Key: "action", Meaning: "What happens to matching traffic.", OPNsense: &ruleType, Default: models.SnippetFieldDefault{Kind: "required"}},
				{Key: "quick", Meaning: "First match wins.", Default: models.SnippetFieldDefault{Kind: "device", Value: "1"}},
				{Key: "sequence", Meaning: "Set by NetDefense.", Default: models.SnippetFieldDefault{Kind: "none"}},
			}},
			{Type: "UNBOUND_HOST_OVERRIDE", Label: "Host Override", Summary: []models.SnippetSummaryField{
				{Key: "hostname", Label: "Host"}, {Key: "domain", Label: "Domain"}, {Key: "server", Label: "Address"},
			}},
		},
	}
}

func renderEffectiveTest(t *testing.T, f Formatter, v *models.EffectiveView) string {
	t.Helper()
	old := color.NoColor
	color.NoColor = true
	defer func() { color.NoColor = old }()
	var buf bytes.Buffer
	switch x := f.(type) {
	case *TableFormatter:
		x.Writer = &buf
	case *SimpleFormatter:
		x.Writer = &buf
	case *DetailedFormatter:
		x.Writer = &buf
	case *JSONFormatter:
		x.Writer = &buf
	}
	if err := f.FormatEffective(v); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func TestEffectiveHumanFormatsMirrorTheTab(t *testing.T) {
	for _, f := range []Formatter{NewTableFormatter(), NewSimpleFormatter()} {
		out := renderEffectiveTest(t, f, effectiveTestView(t, false))
		for _, want := range []string{
			"Device fw1 (ENABLED)",
			"✗ Sync sends nothing [VARIABLE_CONFLICT]",
			"[VARIABLE_CONFLICT] two values", "web, ${port}",
			"! [OU_VARIABLE_CONFLICT] unused",
			"Source → Destination", "lan → 10.0.0.1", "Web (web)", "base · edge", "conflict",
			"web: VARIABLE_CONFLICT: define port once",
			"── local rules (on the device) ──",
			"not lan → any", "late [off]", "VPN network", "applied (not sent)",
			"Host Override (1)", "dns #5", "Host", "www", "a[2Jb", "exa mple.com",
			"shadowed by dns2", "SINGLETON_LOWER_PRIORITY",
			"AGENT_TOO_OLD: upgrade the agent",
			"${pw} = [REDACTED] (device fw1)",
			"VPN networks", "corp",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("%T: missing %q in\n%s", f, want, out)
			}
		}
		if strings.Contains(out, "hunter") || strings.Contains(out, "\x1b") || strings.Contains(out, "\r") || strings.Contains(out, "u-1") {
			t.Errorf("%T: secret, control or internal id shown:\n%s", f, out)
		}
		// Prepend, the local rules, then Append, in that order.
		p, l, a := strings.Index(out, "Prepend"), strings.Index(out, "local rules"), strings.Index(out, "Append")
		if p < 0 || p > l || l > a {
			t.Errorf("%T: rule blocks out of order:\n%s", f, out)
		}
		if strings.Contains(out, "What happens to matching traffic") {
			t.Errorf("%T: meanings without --details", f)
		}
	}
}

func TestEffectiveDetailsAddMeaningsAndTheMatrix(t *testing.T) {
	for _, tc := range []struct {
		f       Formatter
		details bool
	}{{NewTableFormatter(), true}, {NewSimpleFormatter(), true}, {NewDetailedFormatter(), false}} {
		out := renderEffectiveTest(t, tc.f, effectiveTestView(t, tc.details))
		for _, want := range []string{
			"action = pass", "What happens to matching traffic.",
			"Left out, defaults apply: quick=1",
			"Variable", "Organization", "edge=80", "core=81", "✓ fw1=[REDACTED]", "[REDACTED]",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("%T: missing %q in\n%s", tc.f, want, out)
			}
		}
		if strings.Contains(out, "hunter") || strings.Contains(out, "sequence") || strings.Contains(out, "uuid") {
			t.Errorf("%T: secret, unapplied default or internal id shown:\n%s", tc.f, out)
		}
	}
}

func TestEffectiveWithoutTheCatalogue(t *testing.T) {
	v := effectiveTestView(t, true)
	v.Catalogue = nil
	out := renderEffectiveTest(t, NewTableFormatter(), v)
	for _, want := range []string{"UNBOUND_HOST_OVERRIDE (1)", "hostname: www", "Field meanings are unavailable"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
}

func TestEffectiveJSONIsTheBodyAsSent(t *testing.T) {
	v := effectiveTestView(t, false)
	out := renderEffectiveTest(t, &JSONFormatter{}, v)
	var got, want interface{}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal([]byte(effectiveFixture), &want)
	g, _ := json.Marshal(got)
	w, _ := json.Marshal(want)
	if !bytes.Equal(g, w) {
		t.Errorf("json output differs from the body:\n%s", out)
	}
}

func TestEffectiveOUAndTemplate(t *testing.T) {
	var o models.OUEffective
	mustUnmarshal(t, `{"ou":{"name":"edge"},"templates":[{"name":"base","position":"PREPEND"}],
	 "items":[{"snippet":"web","type":"RULE","priority":10,"position":"PREPEND","templates":["base"],"placeholders":["port"],"content":"{\"action\":\"pass\"}"}],
	 "variables":[{"name":"key","value":"s3cret","redacted":true}],
	 "devices":{"total":3,"page":1,"per_page":2,"pages":2,"groups":[{"builds":true,"sync_code":null,"items":[],"variables":[],"issues":[],"warnings":[],"software":null,"vpn_networks":[],"devices":[{"name":"a","status":"ENABLED"},{"name":"b","status":"ENABLED"}]}]}}`, &o)
	out := renderEffectiveTest(t, NewTableFormatter(), &models.EffectiveView{OU: &o})
	for _, want := range []string{"OU edge", "base (PREPEND)", "web: ${port}", "key = [REDACTED]", "Devices (3) · page 2", "✓ builds  a, b  snippets: 0, issues: 0"} {
		if !strings.Contains(strings.ReplaceAll(out, "page 1 of 2", "page 2"), want) {
			t.Errorf("OU: missing %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "s3cret") {
		t.Errorf("OU: secret shown:\n%s", out)
	}

	var tm models.TemplateEffective
	mustUnmarshal(t, `{"template":{"name":"base","position":"APPEND"},"ous":["edge"],"device_count":4,
	 "items":[{"snippet":"web","type":"RULE","priority":10,"position":"APPEND","content":"{\"action\":\"pass\"}",
	  "variables":[{"name":"port","redacted":false,"value":"80","scope":"organization","scope_name":"acme","overrides":[{"scope":"device","scope_name":"fw1","value":"81"}]}]}]}`, &tm)
	out = renderEffectiveTest(t, NewSimpleFormatter(), &models.EffectiveView{Template: &tm})
	for _, want := range []string{"Template base (APPEND)", "Devices: 4", "${port} = 80 (organization), overridden on some devices by device fw1=81"} {
		if !strings.Contains(out, want) {
			t.Errorf("template: missing %q in\n%s", want, out)
		}
	}
	if a, l := strings.Index(out, "    10"), strings.Index(out, "local rules"); a < l {
		t.Errorf("template: an APPEND rule before the local rules:\n%s", out)
	}
}

func mustUnmarshal(t *testing.T, body string, v interface{}) {
	t.Helper()
	if err := json.Unmarshal([]byte(body), v); err != nil {
		t.Fatal(err)
	}
}

// The simple format aligns its columns by visible width across the blocks,
// colour codes included.
func TestEffectiveSimpleColumnsLineUp(t *testing.T) {
	old := color.NoColor
	color.NoColor = false
	defer func() { color.NoColor = old }()
	var buf bytes.Buffer
	f := NewSimpleFormatter()
	f.Writer = &buf
	if err := f.FormatEffective(effectiveTestView(t, true)); err != nil {
		t.Fatal(err)
	}
	col := func(line, word string) int { return visibleLength(line[:strings.Index(line, word)]) }
	var header, prepend, appended, mHeader, mRow string
	for _, line := range strings.Split(buf.String(), "\n") {
		switch {
		case strings.Contains(line, "Action") && strings.Contains(line, "Status"):
			header = line
		case strings.Contains(line, "lan → 10.0.0.1"):
			prepend = line
		case strings.Contains(line, "not lan → any"):
			appended = line
		case strings.Contains(line, "Organization"):
			mHeader = line
		case strings.HasPrefix(stripANSI(line), "  pw "):
			mRow = line
		}
	}
	if header == "" || prepend == "" || appended == "" || mHeader == "" || mRow == "" {
		t.Fatalf("lines not found in\n%s", buf.String())
	}
	if a, b, c := col(header, "Status"), col(prepend, "conflict"), col(appended, "applied"); a != b || b != c {
		t.Errorf("Status column at %d, %d, %d:\n%s\n%s\n%s", a, b, c, header, prepend, appended)
	}
	if a, b := col(mHeader, "Used By"), col(mRow, "admin"); a != b {
		t.Errorf("matrix Used By at %d and %d:\n%s\n%s", a, b, mHeader, mRow)
	}
}

func TestEffectiveSummaryMarksDefaults(t *testing.T) {
	v := effectiveTestView(t, false)
	v.Catalogue = append(v.Catalogue, models.SnippetTypeInfo{Type: "USER",
		Summary: []models.SnippetSummaryField{{Key: "name", Label: "Name"}, {Key: "shell", Label: "Login shell"}},
		Fields:  []models.SnippetField{{Key: "shell", Default: models.SnippetFieldDefault{Kind: "device", Value: "/sbin/nologin"}}}})
	out := renderEffectiveTest(t, NewSimpleFormatter(), v)
	if !strings.Contains(out, "/sbin/nologin (default)") || strings.Contains(out, "admin (default)") {
		t.Errorf("defaults not marked:\n%s", out)
	}
}

// effectiveTypeOrder orders every creatable type, and only those.
func TestEffectiveTypeOrderCoversTheTypes(t *testing.T) {
	got := append([]string{}, effectiveTypeOrder...)
	want := append([]string{}, models.SnippetCreatableTypes...)
	sort.Strings(got)
	sort.Strings(want)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("effectiveTypeOrder %v, creatable types %v", got, want)
	}
}
