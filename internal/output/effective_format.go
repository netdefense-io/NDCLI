package output

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/netdefense-io/NDCLI/internal/models"
	"github.com/netdefense-io/NDCLI/internal/sanitize"
)

// The effective views (`device|ou|template effective`), laid out as NDWeb's
// Effective tab: the build result first, then the rules as one firewall table
// (Prepend, the device's local rules, Append), then every other snippet type
// as a block of label and value rows from the type's catalogue summary, then
// the variables. Details add each snippet's fields with their meanings and
// the variable matrix. -f json prints the server's body as sent.
//
// Values are shown as the server sends them: it redacts secrets, and a
// variable it marks redacted is shown as [REDACTED] whatever its value says.

const effectiveMask = "[REDACTED]"

// effectiveTypeOrder is the order of the type sections: rules, then the
// objects rules and logins refer to, then the rest. A type not listed comes
// last, in the order it first appears.
var effectiveTypeOrder = []string{
	"RULE", "ALIAS", "USER", "GROUP", "AUTH_SERVER", "AUTH_ORDER", "TRUST_CA", "TRUST_CERT",
	"UNBOUND_HOST_OVERRIDE", "UNBOUND_HOST_ALIAS", "UNBOUND_DOMAIN_FORWARD", "UNBOUND_ACL",
	"ZABBIX_SETTINGS", "ZABBIX_USERPARAMETER", "ZABBIX_ALIAS", "CROWDSEC_SETTINGS", "CRON",
}

var effectiveScopes = []string{"organization", "ou", "template", "device"}

// effectiveSnippet is one snippet of any view, as the renderer needs it.
type effectiveSnippet struct {
	name     string
	typ      string
	priority int
	position string
	content  string
	from     string // empty: no From column
	status   string // empty: no Status column
	notes    []string
	vars     []string
}

// effectiveWriter renders one view. boxed draws tables and boxes (table and
// detailed formats); simple prints aligned text.
type effectiveWriter struct {
	w       io.Writer
	boxed   bool
	details bool
	cat     map[string]models.SnippetTypeInfo
}

func renderEffective(w io.Writer, v *models.EffectiveView, boxed, details bool) error {
	cat := make(map[string]models.SnippetTypeInfo, len(v.Catalogue))
	for _, t := range v.Catalogue {
		cat[t.Type] = t
	}
	r := &effectiveWriter{w: w, boxed: boxed, details: details, cat: cat}
	switch {
	case v.Device != nil:
		d := v.Device
		r.heading(fmt.Sprintf("Device %s (%s)", d.Device.Name, d.Device.Status))
		r.build(&d.EffectiveBuild)
	case v.OU != nil:
		r.ou(v.OU)
	case v.Template != nil:
		r.template(v.Template)
	}
	if r.details && len(r.cat) == 0 {
		fmt.Fprintln(w, ColorDim.Sprint("Field meanings are unavailable: the snippet types could not be read."))
	}
	return nil
}

func (f *TableFormatter) FormatEffective(v *models.EffectiveView) error {
	return renderEffective(f.Writer, v, true, v.Details)
}

func (f *SimpleFormatter) FormatEffective(v *models.EffectiveView) error {
	return renderEffective(f.Writer, v, false, v.Details)
}

func (f *DetailedFormatter) FormatEffective(v *models.EffectiveView) error {
	return renderEffective(f.Writer, v, true, true)
}

// FormatEffective prints the server's body as sent.
func (f *JSONFormatter) FormatEffective(v *models.EffectiveView) error {
	return f.output(json.RawMessage(v.Raw))
}

// ── views ───────────────────────────────────────────────────────────────────

func (r *effectiveWriter) heading(text string) {
	fmt.Fprintln(r.w, ColorHeader.Sprint(text))
}

func (r *effectiveWriter) section(text string) {
	fmt.Fprintln(r.w)
	fmt.Fprintln(r.w, ColorHeader.Sprint(text))
}

// build renders one device's build: result, snippets, variables, software.
func (r *effectiveWriter) build(b *models.EffectiveBuild) {
	r.result(b)
	snippets := make([]effectiveSnippet, 0, len(b.Items))
	for i := range b.Items {
		snippets = append(snippets, deviceSnippet(&b.Items[i], b.Builds, b.Variables))
	}
	r.snippets(snippets)

	r.section("Variables")
	if len(b.Variables) == 0 {
		fmt.Fprintln(r.w, "  none")
	} else if r.details {
		r.matrix(b)
	} else {
		for _, v := range b.Variables {
			line := "  " + summaryVariableText(v)
			if len(v.UsedBy) > 0 {
				line += ColorDim.Sprint("  used by " + strings.Join(v.UsedBy, ", "))
			}
			fmt.Fprintln(r.w, line)
		}
	}

	if b.Software != nil || len(b.VpnNetworks) > 0 {
		r.section("Software and networks")
		var lines [][2]string
		if s := b.Software; s != nil {
			lines = appendNames(lines, "Packages present", s.Present)
			lines = appendNames(lines, "Packages absent", s.Absent)
			lines = appendNames(lines, "Repositories", s.Repositories)
			lines = appendNames(lines, "External packages", s.External)
		}
		lines = appendNames(lines, "VPN networks", b.VpnNetworks)
		if len(lines) == 0 {
			fmt.Fprintln(r.w, "  none")
		}
		r.labels("  ", lines)
	}
}

func appendNames(lines [][2]string, label string, names []string) [][2]string {
	if len(names) == 0 {
		return lines
	}
	return append(lines, [2]string{label, strings.Join(names, ", ")})
}

// result says whether a SYNC sends anything, and lists what stops it.
func (r *effectiveWriter) result(b *models.EffectiveBuild) {
	if b.Builds {
		fmt.Fprintln(r.w, ColorSuccess.Sprint("✓ Sync builds"))
	} else {
		line := "✗ Sync sends nothing"
		if b.SyncCode != nil && *b.SyncCode != "" {
			line += " [" + *b.SyncCode + "]"
		}
		fmt.Fprintln(r.w, ColorError.Sprint(line))
	}
	for _, issue := range b.Issues {
		r.issue(ColorError.Sprint("  ✗ "), issue)
	}
	for _, issue := range b.Warnings {
		r.issue(ColorWarning.Sprint("  ! "), issue)
	}
}

func (r *effectiveWriter) issue(mark string, issue models.EffectiveIssue) {
	fmt.Fprintf(r.w, "%s[%s] %s\n", mark, issue.Code, oneLine(issue.Message))
	refs := append([]string{}, issue.Snippets...)
	for _, name := range issue.Variables {
		refs = append(refs, "${"+name+"}")
	}
	if len(refs) > 0 {
		fmt.Fprintln(r.w, ColorDim.Sprint("      "+strings.Join(refs, ", ")))
	}
}

func (r *effectiveWriter) ou(o *models.OUEffective) {
	r.heading("OU " + o.OU.Name)
	names := make([]string, 0, len(o.Templates))
	for _, t := range o.Templates {
		names = append(names, fmt.Sprintf("%s (%s)", t.Name, t.Position))
	}
	r.labels("", [][2]string{{"Templates", orNone(strings.Join(names, ", "))}})

	r.section("OU snippets")
	snippets := make([]effectiveSnippet, 0, len(o.Items))
	for _, it := range o.Items {
		s := effectiveSnippet{
			name: it.Snippet, typ: it.Type, priority: it.Priority, position: it.Position,
			content: it.Content, from: strings.Join(it.Templates, ", "),
		}
		for _, p := range it.Placeholders {
			s.vars = append(s.vars, "${"+p+"}")
		}
		snippets = append(snippets, s)
	}
	if len(snippets) == 0 {
		fmt.Fprintln(r.w, "  none")
	}
	r.snippets(snippets)

	r.section("OU variables")
	if len(o.Variables) == 0 {
		fmt.Fprintln(r.w, "  none")
	}
	for _, v := range o.Variables {
		fmt.Fprintf(r.w, "  %s = %s\n", v.Name, variableValue(v.Value, v.Redacted))
	}

	p := o.Devices
	title := fmt.Sprintf("Devices (%d)", p.Total)
	if p.Pages > 1 || p.Page > 1 {
		title += fmt.Sprintf(" · page %d of %d", p.Page, p.Pages)
	}
	r.section(title)
	if len(p.Groups) == 0 {
		fmt.Fprintln(r.w, "  none")
	}
	for i := range p.Groups {
		g := &p.Groups[i]
		names := make([]string, 0, len(g.Devices))
		for _, d := range g.Devices {
			names = append(names, d.Name)
		}
		if r.details {
			fmt.Fprintln(r.w)
			r.heading("── " + strings.Join(names, ", "))
			r.build(&g.EffectiveBuild)
			continue
		}
		mark := ColorSuccess.Sprint("✓ builds")
		if !g.Builds {
			mark = ColorError.Sprint("✗ sends nothing")
			if g.SyncCode != nil && *g.SyncCode != "" {
				mark = ColorError.Sprint("✗ sends nothing [" + *g.SyncCode + "]")
			}
		}
		fmt.Fprintf(r.w, "  %s  %s  %s\n", mark, strings.Join(names, ", "),
			ColorDim.Sprintf("snippets: %d, issues: %d", len(g.Items), len(g.Issues)))
	}
	if !r.details && len(p.Groups) > 0 {
		fmt.Fprintln(r.w, ColorDim.Sprint("  Each device's build: --details, or ndcli device effective <name>"))
	}
}

func (r *effectiveWriter) template(t *models.TemplateEffective) {
	r.heading(fmt.Sprintf("Template %s (%s)", t.Template.Name, t.Template.Position))
	r.labels("", [][2]string{
		{"OUs", orNone(strings.Join(t.OUs, ", "))},
		{"Devices", fmt.Sprint(t.DeviceCount)},
	})
	r.section("Snippets")
	if len(t.Items) == 0 {
		fmt.Fprintln(r.w, "  none")
	}
	snippets := make([]effectiveSnippet, 0, len(t.Items))
	for _, it := range t.Items {
		s := effectiveSnippet{name: it.Snippet, typ: it.Type, priority: it.Priority, position: it.Position, content: it.Content}
		for _, v := range it.Variables {
			line := "${" + v.Name + "} = "
			if v.Scope != nil {
				line += variableValue(v.Value, v.Redacted) + " " + scopeText(*v.Scope, v.ScopeName)
			} else {
				line += "—"
			}
			var overrides []string
			for _, o := range v.Overrides {
				text := o.Scope
				if o.ScopeName != nil {
					text += " " + *o.ScopeName
				}
				overrides = append(overrides, text+"="+variableValue(o.Value, v.Redacted))
			}
			if len(overrides) > 0 {
				line += ", overridden on some devices by " + strings.Join(overrides, ", ")
			}
			s.vars = append(s.vars, line)
		}
		snippets = append(snippets, s)
	}
	r.snippets(snippets)
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

// labels prints aligned "Label: value" lines.
func (r *effectiveWriter) labels(indent string, lines [][2]string) {
	width := 0
	for _, l := range lines {
		width = max(width, visibleLength(l[0]))
	}
	for _, l := range lines {
		pad := strings.Repeat(" ", width-visibleLength(l[0]))
		fmt.Fprintf(r.w, "%s%s:%s %s\n", indent, l[0], pad, l[1])
	}
}

// ── items ───────────────────────────────────────────────────────────────────

// deviceSnippet turns a build item into what the renderer shows: its
// resolved content, where it comes from, its status and why.
func deviceSnippet(it *models.EffectiveItem, builds bool, summary []models.EffectiveVariable) effectiveSnippet {
	s := effectiveSnippet{name: it.Snippet, typ: it.Type, priority: it.Priority, content: it.Content, status: it.Status}
	if it.Position != nil {
		s.position = *it.Position
	}
	if it.ContentResolved != nil {
		s.content = *it.ContentResolved
	}
	if it.Status == "applied" && !builds {
		s.status = "applied (not sent)"
	}
	if it.Source == "vpn_auto_rule" {
		s.from = "VPN network"
	} else {
		from := make([]string, 0, len(it.Templates))
		for _, t := range it.Templates {
			text := t.Name
			if len(t.ViaOUs) > 0 {
				text += " · " + strings.Join(t.ViaOUs, ", ")
			}
			from = append(from, text)
		}
		s.from = strings.Join(from, "; ")
	}
	for _, reason := range it.Reasons {
		note := reason.Code
		if reason.Unblock != nil && *reason.Unblock != "" {
			note += ": " + oneLine(*reason.Unblock)
		}
		s.notes = append(s.notes, note)
	}
	if len(it.ShadowedBy) > 0 {
		s.notes = append(s.notes, "shadowed by "+strings.Join(it.ShadowedBy, ", "))
	}
	redacted := map[string]bool{}
	for _, v := range summary {
		if v.Redacted {
			redacted[v.Name] = true
		}
	}
	for _, v := range it.Variables {
		v.Redacted = v.Redacted || redacted[v.Name]
		s.vars = append(s.vars, itemVariableText(v))
	}
	return s
}

// snippets renders the type sections: rules as one table, every other type
// as a block per snippet.
func (r *effectiveWriter) snippets(items []effectiveSnippet) {
	order := map[string]int{}
	for i, t := range effectiveTypeOrder {
		order[t] = i
	}
	var types []string
	groups := map[string][]effectiveSnippet{}
	for _, s := range items {
		if _, ok := groups[s.typ]; !ok {
			types = append(types, s.typ)
		}
		groups[s.typ] = append(groups[s.typ], s)
	}
	sort.SliceStable(types, func(i, j int) bool {
		ri, ok := order[types[i]]
		if !ok {
			ri = len(order)
		}
		rj, ok := order[types[j]]
		if !ok {
			rj = len(order)
		}
		return ri < rj
	})
	for _, t := range types {
		label := t
		if info, ok := r.cat[t]; ok && info.Label != "" {
			label = info.Label
		}
		r.section(fmt.Sprintf("%s (%d)", label, len(groups[t])))
		if t == "RULE" {
			r.rules(groups[t])
		} else {
			for _, s := range groups[t] {
				r.block(s)
			}
		}
	}
}

func (r *effectiveWriter) fields(typ string) []models.SnippetField {
	return r.cat[typ].Fields
}

// rules renders the firewall table: Prepend, the device's local rules, Append.
func (r *effectiveWriter) rules(items []effectiveSnippet) {
	headers := []string{"#", "Action", "Direction", "Interface", "Proto", "Source → Destination", "Port", "Description"}
	withFrom := slices.ContainsFunc(items, func(s effectiveSnippet) bool { return s.from != "" })
	withStatus := slices.ContainsFunc(items, func(s effectiveSnippet) bool { return s.status != "" })
	if withFrom {
		headers = append(headers, "From")
	}
	if withStatus {
		headers = append(headers, "Status")
	}
	var prepend, appendBlock []effectiveSnippet
	for _, s := range items {
		if s.position == "APPEND" {
			appendBlock = append(appendBlock, s)
		} else {
			prepend = append(prepend, s)
		}
	}
	row := func(s effectiveSnippet) []string {
		rule := ruleOf(s.content, r.fields(s.typ))
		desc := s.name
		if rule.description != "" {
			desc = rule.description + " (" + s.name + ")"
		}
		if rule.off {
			desc += " [off]"
		}
		cells := []string{fmt.Sprint(s.priority), rule.action, rule.direction, rule.iface, rule.proto,
			rule.source + " → " + rule.destination, rule.port, desc}
		if withFrom {
			cells = append(cells, s.from)
		}
		if withStatus {
			cells = append(cells, statusText(s.status))
		}
		return cells
	}
	const local = "── local rules (on the device) ──"
	if r.boxed {
		t := NewStyledTable(headers)
		block := func(title string, list []effectiveSnippet) {
			t.AppendBand(ColorHeader.Sprint(title))
			if len(list) == 0 {
				t.AppendBand(ColorDim.Sprint("none"))
			}
			for _, s := range list {
				t.Append(row(s))
			}
		}
		block("Prepend", prepend)
		t.AppendBand(ColorDim.Sprint(local))
		block("Append", appendBlock)
		t.RenderTo(r.w)
	} else {
		t := &plainTable{indent: "    "}
		t.row(headers)
		block := func(title string, list []effectiveSnippet) {
			t.band("  " + title)
			if len(list) == 0 {
				t.band("    none")
			}
			for _, s := range list {
				t.row(row(s))
			}
		}
		block("Prepend", prepend)
		t.band("  " + local)
		block("Append", appendBlock)
		t.render(r.w)
	}
	for _, s := range items {
		if len(s.notes) > 0 {
			fmt.Fprintf(r.w, "  %s: %s\n", s.name, strings.Join(s.notes, "; "))
		}
		if len(s.vars) > 0 && !r.details {
			fmt.Fprintf(r.w, "  %s: %s\n", s.name, strings.Join(s.vars, "; "))
		}
		if r.details {
			r.detail(s)
		}
	}
}

// block renders one snippet of a type other than RULE.
func (r *effectiveWriter) block(s effectiveSnippet) {
	var lines [][2]string
	if s.from != "" {
		lines = append(lines, [2]string{"From", s.from})
	}
	if s.status != "" {
		lines = append(lines, [2]string{"Status", statusText(s.status)})
	}
	for _, note := range s.notes {
		lines = append(lines, [2]string{"Why", note})
	}
	for _, v := range s.vars {
		lines = append(lines, [2]string{"Variable", v})
	}
	parts, off, ok := summaryOf(s.content, r.cat[s.typ].Summary, r.fields(s.typ))
	if !ok {
		lines = append(lines, [2]string{"Content", "not a JSON object (see --details)"})
	}
	lines = append(lines, parts...)
	title := fmt.Sprintf("%s #%d", s.name, s.priority)
	if off {
		title += " [off]"
	}
	if r.boxed {
		box := &fieldBox{title: title}
		for _, l := range lines {
			box.field(l[0], l[1])
		}
		box.render(BaseFormatter{Writer: r.w})
	} else {
		fmt.Fprintln(r.w, "  "+title)
		r.labels("    ", lines)
	}
	if r.details {
		r.detail(s)
	}
}

func statusText(status string) string {
	switch status {
	case "applied":
		return ColorSuccess.Sprint(status)
	case "shadowed", "applied (not sent)":
		return ColorDim.Sprint(status)
	case "unresolved":
		return ColorWarning.Sprint(status)
	default:
		return ColorError.Sprint(status)
	}
}

// detail lists a snippet's variables and every field of its content with the
// catalogue's meaning, then the fields it leaves out.
func (r *effectiveWriter) detail(s effectiveSnippet) {
	indent := "    "
	fmt.Fprintln(r.w, ColorHeader.Sprintf("  %s", s.name))
	if s.typ == "RULE" {
		for _, v := range s.vars {
			fmt.Fprintln(r.w, indent+"Variable "+v)
		}
	}
	entries, ok := orderedObject(s.content)
	if !ok {
		for _, line := range strings.Split(s.content, "\n") {
			fmt.Fprintln(r.w, indent+line)
		}
		return
	}
	fields := r.fields(s.typ)
	width := boxWidthLimit() - len(indent) - 4
	if width < 40 {
		width = 40
	}
	present := map[string]bool{}
	var ignored []string
	for _, e := range entries {
		present[e.key] = true
		if isInternalID(e.key) {
			continue
		}
		value := inlineValue(e.value)
		if descriptionKeys[e.key] {
			value = withoutMarkers(value)
		}
		field := fieldFor(fields, e.key)
		if field != nil && notApplied(field) {
			ignored = append(ignored, oneLine(e.key))
			continue
		}
		if value == "" {
			value = `""`
		}
		fmt.Fprintln(r.w, indent+ColorLabel.Sprint(oneLine(e.key))+" = "+value)
		if field != nil && field.Meaning != "" {
			for _, m := range wrapToWidth(field.Meaning, width) {
				fmt.Fprintln(r.w, indent+"    "+ColorDim.Sprint(m))
			}
		}
	}
	var defaults []string
	for i := range fields {
		f := &fields[i]
		if present[f.Key] || strings.HasSuffix(f.Key, "*") || strings.Contains(f.Key, ".") || isInternalID(f.Key) || notApplied(f) {
			continue
		}
		switch f.Default.Kind {
		case "required":
			defaults = append(defaults, f.Key+" (required)")
		case "kept":
			defaults = append(defaults, f.Key+" (kept on device)")
		default:
			if f.Default.Value != nil {
				defaults = append(defaults, f.Key+"="+inlineValue(f.Default.Value))
			} else {
				defaults = append(defaults, f.Key)
			}
		}
	}
	r.dimList(indent, width, "Stored, not applied by the device: ", ignored)
	r.dimList(indent, width, "Left out, defaults apply: ", defaults)
}

func (r *effectiveWriter) dimList(indent string, width int, title string, names []string) {
	if len(names) == 0 {
		return
	}
	for i, line := range wrapToWidth(title+strings.Join(names, ", "), width) {
		if i > 0 {
			line = "  " + line
		}
		fmt.Fprintln(r.w, indent+ColorDim.Sprint(line))
	}
}

// compactJSON is v as one line of JSON, with <, > and & as written.
func compactJSON(v interface{}) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return strings.TrimSuffix(b.String(), "\n")
}

// plainTable aligns columns by visible width, so colour codes and non-ASCII
// text do not shift them, with band lines that leave the widths alone.
type plainTable struct {
	indent string
	lines  []plainLine
}

type plainLine struct {
	band  string
	cells []string
}

func (t *plainTable) row(cells []string) { t.lines = append(t.lines, plainLine{cells: cells}) }
func (t *plainTable) band(text string)   { t.lines = append(t.lines, plainLine{band: text}) }

func (t *plainTable) render(w io.Writer) {
	var widths []int
	for _, l := range t.lines {
		for i, c := range l.cells {
			if i == len(widths) {
				widths = append(widths, 0)
			}
			widths[i] = max(widths[i], visibleLength(c))
		}
	}
	for _, l := range t.lines {
		if l.cells == nil {
			fmt.Fprintln(w, l.band)
			continue
		}
		var b strings.Builder
		b.WriteString(t.indent)
		for i, c := range l.cells {
			b.WriteString(c)
			if i < len(l.cells)-1 {
				b.WriteString(strings.Repeat(" ", widths[i]-visibleLength(c)+2))
			}
		}
		fmt.Fprintln(w, b.String())
	}
}

// ── variables ───────────────────────────────────────────────────────────────

func variableValue(value *string, redacted bool) string {
	if redacted {
		return effectiveMask
	}
	if value == nil {
		return "—"
	}
	return oneLine(*value)
}

// oneLine keeps a server value on its line: a carriage return could
// overwrite the row it is printed in, and a newline or tab breaks the table.
func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == '\t' {
			return ' '
		}
		return r
	}, s)
}

func scopeText(scope string, name *string) string {
	if scope == "organization" || name == nil || *name == "" {
		return "(" + scope + ")"
	}
	return "(" + scope + " " + *name + ")"
}

func itemVariableText(v models.EffectiveVariable) string {
	text := "${" + v.Name + "}"
	switch v.Status {
	case "resolved":
		text += " = " + variableValue(v.Value, v.Redacted)
		if v.Scope != nil {
			text += " " + scopeText(*v.Scope, v.ScopeName)
		}
		if len(v.Shadowed) > 0 {
			text += " override"
		}
	default:
		text += " " + v.Status
	}
	return text
}

func summaryVariableText(v models.EffectiveVariable) string {
	text := itemVariableText(v)
	if v.Status == "varies" {
		text += " (per snippet: see --details)"
	}
	return text
}

type matrixCell struct {
	def  models.EffectiveDefinition
	wins bool
}

// matrix renders one row per variable and one column per scope, the winning
// definition marked; a cell can hold several definitions (two OUs).
func (r *effectiveWriter) matrix(b *models.EffectiveBuild) {
	headers := []string{"Variable", "Organization", "OU", "Template", "Device", "Used By"}
	t := NewStyledTable(headers)
	plain := &plainTable{indent: "  "}
	plain.row(headers)
	for _, v := range b.Variables {
		sources := []models.EffectiveVariable{v}
		for _, it := range b.Items {
			for _, iv := range it.Variables {
				if iv.Name == v.Name {
					sources = append(sources, iv)
				}
			}
		}
		redacted := false
		var cells []matrixCell
		add := func(d models.EffectiveDefinition, wins bool) {
			for i := range cells {
				if cells[i].def.Scope == d.Scope && ptrEq(cells[i].def.ScopeName, d.ScopeName) && ptrEq(cells[i].def.Value, d.Value) {
					cells[i].wins = cells[i].wins || wins
					return
				}
			}
			cells = append(cells, matrixCell{def: d, wins: wins})
		}
		for _, s := range sources {
			redacted = redacted || s.Redacted
			if s.Status == "resolved" && s.Scope != nil {
				add(models.EffectiveDefinition{Scope: *s.Scope, ScopeName: s.ScopeName, Value: s.Value}, true)
			}
			for _, d := range s.Shadowed {
				add(d, false)
			}
		}
		name := v.Name
		if v.Status != "resolved" {
			name += " (" + v.Status + ")"
		}
		row := []string{name}
		for _, scope := range effectiveScopes {
			var parts []string
			for _, c := range cells {
				if c.def.Scope != scope {
					continue
				}
				text := variableValue(c.def.Value, redacted)
				if scope != "organization" && c.def.ScopeName != nil {
					text = *c.def.ScopeName + "=" + text
				}
				if c.wins {
					text = ColorSuccess.Sprint("✓ " + text)
				}
				parts = append(parts, text)
			}
			row = append(row, strings.Join(parts, ", "))
		}
		row = append(row, strings.Join(v.UsedBy, ", "))
		t.Append(row)
		plain.row(row)
	}
	if r.boxed {
		t.RenderTo(r.w)
	} else {
		plain.render(r.w)
	}
	fmt.Fprintln(r.w, ColorDim.Sprint("  ✓ the value a snippet on the device gets"))
}

func ptrEq(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// ── content ─────────────────────────────────────────────────────────────────

type contentEntry struct {
	key   string
	value interface{}
}

// orderedObject reads a snippet's content as a JSON object, keys in the
// content's own order. The content is a second decode: it is scrubbed of
// control characters, escaped ones included, before it is read.
func orderedObject(content string) ([]contentEntry, bool) {
	dec := json.NewDecoder(bytes.NewReader(sanitize.JSON([]byte(content))))
	dec.UseNumber()
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, false
	}
	var out []contentEntry
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, false
		}
		key, _ := tok.(string)
		var value interface{}
		if err := dec.Decode(&value); err != nil {
			return nil, false
		}
		out = append(out, contentEntry{key: key, value: value})
	}
	return out, true
}

func contentMap(entries []contentEntry) map[string]interface{} {
	m := make(map[string]interface{}, len(entries))
	for _, e := range entries {
		m[e.key] = e.value
	}
	return m
}

// valueAt is the value at a dotted path; ok false when a step is missing.
func valueAt(m map[string]interface{}, path string) (interface{}, bool) {
	var value interface{} = m
	for _, step := range strings.Split(path, ".") {
		obj, isObj := value.(map[string]interface{})
		if !isObj {
			return nil, false
		}
		if value, isObj = obj[step]; !isObj {
			return nil, false
		}
	}
	return value, true
}

func isInternalID(key string) bool { return key == "uuid" || strings.HasSuffix(key, "_uuid") }

func notApplied(f *models.SnippetField) bool {
	return (f.Applied != nil && !*f.Applied) || f.Default.Kind == "none"
}

// fieldFor is a key's catalogue entry: the exact key, else for a top-level
// key the longest "prefix*" entry that matches it.
func fieldFor(fields []models.SnippetField, key string) *models.SnippetField {
	var best *models.SnippetField
	for i := range fields {
		f := &fields[i]
		if f.Key == key {
			return f
		}
		if strings.Contains(key, ".") || !strings.HasSuffix(f.Key, "*") {
			continue
		}
		prefix := strings.TrimSuffix(f.Key, "*")
		if strings.HasPrefix(key, prefix) && (best == nil || len(prefix) > len(best.Key)-1) {
			best = f
		}
	}
	return best
}

// readField is a field's value in the content, else the catalogue's default
// when it has one; ok false when neither.
func readField(m map[string]interface{}, key string, fields []models.SnippetField) (interface{}, bool) {
	if v, ok := valueAt(m, key); ok {
		return v, true
	}
	f := fieldFor(fields, key)
	if f == nil || f.Default.Value == nil {
		return nil, false
	}
	switch f.Default.Kind {
	case "required", "kept", "none":
		return nil, false
	}
	return f.Default.Value, true
}

// inlineValue is a value as one line: scalars as text, a list of scalars
// joined with commas, anything else as compact JSON.
func inlineValue(v interface{}) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		return oneLine(x)
	case json.Number:
		return x.String()
	case bool, float64:
		return fmt.Sprint(x)
	case []interface{}:
		parts := make([]string, 0, len(x))
		for _, e := range x {
			switch e.(type) {
			case map[string]interface{}, []interface{}:
				return compactJSON(x)
			}
			parts = append(parts, inlineValue(e))
		}
		return strings.Join(parts, ", ")
	default:
		return compactJSON(x)
	}
}

func flagSet(v interface{}) bool {
	switch x := v.(type) {
	case bool:
		return x
	case json.Number:
		return x.String() == "1"
	case float64:
		return x == 1
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "1", "true", "yes", "on":
			return true
		}
	}
	return false
}

func flagUnset(v interface{}) bool {
	switch x := v.(type) {
	case bool:
		return !x
	case json.Number:
		return x.String() == "0"
	case float64:
		return x == 0
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "", "0", "false", "no", "off":
			return true
		}
	}
	return false
}

// inverts maps an inversion flag to the field it turns into "not <value>".
var inverts = map[string]string{
	"interfacenot":    "interface",
	"received-on-not": "received-on",
	"source_not":      "source_net",
	"destination_not": "destination_net",
}

var descriptionKeys = map[string]bool{"description": true, "descr": true}

var ownershipMarker = regexp.MustCompile(`\s*\[nd-(?:snip|template):[^\]]*\]`)

// withoutMarkers drops NetDefense's ownership markers from a description.
func withoutMarkers(s string) string {
	return strings.TrimSpace(ownershipMarker.ReplaceAllString(s, ""))
}

const summaryMax = 60

// summaryOf is the compact view of one snippet: one label and value per
// summary field the content sets or whose default has a value. off is true
// when the snippet's own switch (enabled, or a user's disabled) says off.
// Without a catalogue summary, every top-level key but the internal ids is
// listed. ok is false for content that is not a JSON object.
func summaryOf(content string, summary []models.SnippetSummaryField, fields []models.SnippetField) (parts [][2]string, off, ok bool) {
	entries, ok := orderedObject(content)
	if !ok {
		return nil, false, false
	}
	m := contentMap(entries)
	if v, set := readField(m, "enabled", fields); set && flagUnset(v) {
		off = true
	}
	if v, set := readField(m, "disabled", fields); set && flagSet(v) {
		off = true
	}
	if len(summary) == 0 {
		for _, e := range entries {
			if !isInternalID(e.key) && !strings.HasPrefix(e.key, "%") {
				summary = append(summary, models.SnippetSummaryField{Key: e.key, Label: oneLine(e.key)})
			}
		}
	}
	inverted := map[string]bool{}
	for flag, target := range inverts {
		if v, set := readField(m, flag, fields); set && flagSet(v) {
			inverted[target] = true
		}
	}
	for _, s := range summary {
		if _, isFlag := inverts[s.Key]; isFlag || s.Key == "enabled" || s.Key == "disabled" {
			continue
		}
		v, set := readField(m, s.Key, fields)
		text := ""
		if set && v != nil {
			text = inlineValue(v)
		}
		if descriptionKeys[s.Key] {
			text = withoutMarkers(text)
		}
		if text == "" {
			continue
		}
		if inverted[s.Key] {
			text = "not " + text
		}
		if !descriptionKeys[s.Key] && len([]rune(text)) > summaryMax {
			text = string([]rune(text)[:summaryMax]) + "…"
		}
		if _, inContent := valueAt(m, s.Key); !inContent {
			text += ColorDim.Sprint(" (default)")
		}
		parts = append(parts, [2]string{s.Label, text})
	}
	return parts, off, true
}

// effectiveRule is a RULE snippet as one row of the firewall table.
type effectiveRule struct {
	action, direction, iface, proto string
	source, destination, port       string
	description                     string
	off                             bool
}

var ipVersions = map[string]string{"inet": "IPv4", "inet6": "IPv6", "inet46": "IPv4+6"}

func ruleOf(content string, fields []models.SnippetField) effectiveRule {
	entries, ok := orderedObject(content)
	if !ok {
		return effectiveRule{description: "content is not a JSON object"}
	}
	m := contentMap(entries)
	text := func(key string) string {
		v, set := readField(m, key, fields)
		if !set {
			return ""
		}
		return inlineValue(v)
	}
	anyIfEmpty := func(s string) string {
		if strings.TrimSpace(s) == "" {
			return "any"
		}
		return s
	}
	end := func(key, flag string) string {
		s := anyIfEmpty(text(key))
		if v, set := readField(m, flag, fields); set && flagSet(v) {
			s = "not " + s
		}
		return s
	}
	var rule effectiveRule
	rule.action = text("action")
	rule.direction = text("direction")
	rule.iface = end("interface", "interfacenot")
	ip := text("ipprotocol")
	if name, known := ipVersions[ip]; known {
		ip = name
	}
	rule.proto = strings.TrimSpace(ip + " " + text("protocol"))
	rule.source = end("source_net", "source_not")
	if port := strings.TrimSpace(text("source_port")); port != "" && port != "any" {
		rule.source += " port " + port
	}
	rule.destination = end("destination_net", "destination_not")
	rule.port = anyIfEmpty(text("destination_port"))
	desc := text("description")
	if desc == "" {
		desc = text("descr")
	}
	rule.description = withoutMarkers(desc)
	if v, set := readField(m, "enabled", fields); set && flagUnset(v) {
		rule.off = true
	}
	return rule
}
