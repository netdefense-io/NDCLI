package mcp

import (
	"context"
	"encoding/json"
	"slices"
	"sort"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/netdefense-io/NDCLI/internal/models"
	"github.com/netdefense-io/NDCLI/internal/service"
)

type effectiveInput struct {
	Organization    string `json:"organization,omitempty"`
	Device          string `json:"device,omitempty"`
	OU              string `json:"ou,omitempty"`
	Template        string `json:"template,omitempty"`
	IncludeInactive bool   `json:"include_inactive,omitempty"`
	Page            int    `json:"page,omitempty"`
	PerPage         int    `json:"per_page,omitempty"`
	FieldMeanings   bool   `json:"field_meanings,omitempty"`
}

// effectiveRead is one effective read: the body as sent, and the snippet
// types it holds.
type effectiveRead func(context.Context, string, *effectiveInput) (models.DisplayJSON, []string, error)

func buildTypes(types map[string]bool, items []models.EffectiveItem) {
	for _, it := range items {
		types[it.Type] = true
	}
}

func typeList(types map[string]bool) []string {
	out := make([]string, 0, len(types))
	for t := range types {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

func fieldMeaningsProperty() map[string]interface{} {
	return boolProperty("Also return, in data.snippet_types, the summary and field catalogue (meaning, OPNsense " +
		"setting, default, applied) of each snippet type in the result; when the snippet types cannot be read, " +
		"snippet_types is null and snippet_types_error says why")
}

// effectiveMeanings is the part every effective tool's description shares.
const effectiveMeanings = "Returns the server's effective view as sent, in data.effective. An item's content is the " +
	"snippet's JSON as stored (content_resolved: with its placeholders substituted); what each content key means, " +
	"what OPNsense calls it and what applies when it is left out come from the snippet types " +
	"(GET /api/v1/snippet-types: fields[].meaning, fields[].default, fields[].applied false for a key the device stores " +
	"but never applies, and summary, the keys worth showing first). Rules apply in the order Prepend, then the " +
	"device's own local rules, then Append. field_meanings=true adds those catalogue entries for the result's " +
	"types in data.snippet_types. Secrets are redacted by the server as [REDACTED]; a variable with " +
	"redacted true never shows its value."

const effectiveStatuses = "Each item has a status: applied (sent as shown when the build succeeds), shadowed (a " +
	"single-instance snippet another one at a lower priority number displaces; shadowed_by names it), conflict, " +
	"unresolved (a placeholder resolves nowhere) or blocked; reasons carry the code a SYNC returns and, in unblock, " +
	"what would lift it. builds is false whenever issues is not empty: a SYNC then sends nothing, items marked " +
	"applied included, and sync_code is the code it returns."

func (s *Server) registerEffectiveTools() {
	s.addTool(&mcp.Tool{
		Name: "ndcli.device.effective",
		Description: "What a SYNC of the device would send, item by item, and why; nothing is sent. Each item carries its " +
			"snippet, type, priority, position, the templates and OUs that bring it, its status and reasons, and every " +
			"placeholder's winning value and scope with the definitions it shadows. " + effectiveStatuses + " " +
			"variables summarizes each variable across the build (status varies: read each item's own). " +
			"A device that is not ENABLED is refused unless include_inactive is true. " + effectiveMeanings,
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"organization":     organizationProperty(),
				"field_meanings":   fieldMeaningsProperty(),
				"device":           stringProperty("Device name"),
				"include_inactive": boolProperty("Build a device that is not ENABLED too"),
			},
			"required": []string{"device"},
		},
	}, s.handleEffective(func(ctx context.Context, org string, in *effectiveInput) (models.DisplayJSON, []string, error) {
		d, raw, err := s.svc.DeviceEffective(ctx, org, in.Device, service.EffectiveOpts{IncludeInactive: in.IncludeInactive})
		if err != nil {
			return nil, nil, err
		}
		types := map[string]bool{}
		buildTypes(types, d.Items)
		return raw, typeList(types), nil
	}))

	s.addTool(&mcp.Tool{
		Name: "ndcli.ou.effective",
		Description: "What an OU contributes (its templates, their snippets in priority order with their placeholders, " +
			"its own variables) and a page of its member devices in devices.groups, each group the devices whose " +
			"build reads exactly the same, built as ndcli.device.effective builds it. A device's build also depends " +
			"on its other OUs, so the contribution alone is not what it receives. " + effectiveStatuses + " " +
			effectiveMeanings,
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"organization":     organizationProperty(),
				"field_meanings":   fieldMeaningsProperty(),
				"ou":               stringProperty("OU name"),
				"include_inactive": boolProperty("Build member devices that are not ENABLED too"),
				"page":             intProperty("Page of member devices", 1),
				"per_page":         intProperty("Member devices per page (at most 25)", 10),
			},
			"required": []string{"ou"},
		},
	}, s.handleEffective(func(ctx context.Context, org string, in *effectiveInput) (models.DisplayJSON, []string, error) {
		o, raw, err := s.svc.OUEffective(ctx, org, in.OU,
			service.EffectiveOpts{IncludeInactive: in.IncludeInactive, Page: in.Page, PerPage: in.PerPage})
		if err != nil {
			return nil, nil, err
		}
		types := map[string]bool{}
		for _, it := range o.Items {
			types[it.Type] = true
		}
		for _, g := range o.Devices.Groups {
			buildTypes(types, g.Items)
		}
		return raw, typeList(types), nil
	}))

	s.addTool(&mcp.Tool{
		Name: "ndcli.template.effective",
		Description: "A template's snippets in priority order with, per placeholder, the value a device gets when no " +
			"other definition reaches it (template over organization) and, in overrides, the definitions that win on " +
			"some device receiving the template. There is no final value or build check without a device: " +
			"ndcli.device.effective has those. " + effectiveMeanings,
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"organization":   organizationProperty(),
				"field_meanings": fieldMeaningsProperty(),
				"template":       stringProperty("Template name"),
			},
			"required": []string{"template"},
		},
	}, s.handleEffective(func(ctx context.Context, org string, in *effectiveInput) (models.DisplayJSON, []string, error) {
		t, raw, err := s.svc.TemplateEffective(ctx, org, in.Template)
		if err != nil {
			return nil, nil, err
		}
		types := map[string]bool{}
		for _, it := range t.Items {
			types[it.Type] = true
		}
		return raw, typeList(types), nil
	}))
}

func (s *Server) handleEffective(read effectiveRead) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if err := s.svc.RequireAuth(); err != nil {
			return s.errorResult(err)
		}
		argsJSON, _ := json.Marshal(req.Params.Arguments)
		input, err := parseInput[effectiveInput](argsJSON)
		if err != nil {
			return s.errorResult(err)
		}
		org, err := s.svc.ResolveOrg(input.Organization)
		if err != nil {
			return s.errorResult(err)
		}
		apiCtx, cancel := contextWithTimeout()
		defer cancel()
		raw, types, err := read(apiCtx, org, input)
		if err != nil {
			return s.errorResult(err)
		}
		data := map[string]interface{}{"effective": json.RawMessage(raw)}
		if input.FieldMeanings {
			catalogue, err := s.svc.SnippetCatalogue(apiCtx)
			if err != nil {
				// The view is already read: a failed catalogue costs the meanings only.
				data["snippet_types"] = nil
				data["snippet_types_error"] = err.Error()
				return s.successResult(data, "")
			}
			entries := map[string]interface{}{}
			for _, info := range catalogue {
				if slices.Contains(types, info.Type) {
					entries[info.Type] = map[string]interface{}{"label": info.Label, "summary": info.Summary, "fields": info.Fields}
				}
			}
			data["snippet_types"] = entries
		}
		return s.successResult(data, "")
	}
}
