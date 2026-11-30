package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/netdefense-io/NDCLI/internal/api"
	"github.com/netdefense-io/NDCLI/internal/models"
	"github.com/netdefense-io/NDCLI/internal/service"
)

// deviceKeyStateDescription is the wording for the key mismatch fields on
// both device tools.
const deviceKeyStateDescription = "A device whose agent presents a key other than the one bound to it carries `key_state: \"mismatch\"`, `key_state_detail` (bound_kid, presented_kid, source, since) and `rebind_hint`: its tasks fail until it is rebound. `ndcli.device.rebind_token` only issues the token: a human must paste it into the device's OPNsense \"Re-bind Token\" field (Show Advanced) and the device is then re-approved (`ndcli.device.approve`); no MCP tool performs the paste. Those fields are absent when no mismatch is known."

// deviceOnlineDescription is the single wording for `online` on every tool
// that returns devices: NDManager answers it from its online-device registry, and null means
// the registry could not be read, which says nothing about the device.
const deviceOnlineDescription = "Each device carries `online`: " + deviceOnlineMeaning

// deviceOnlineMeaning is what each value of `online` means.
const deviceOnlineMeaning = "true while a broker holds its connection, false when the control plane knows it is not connected, null when the control plane could not tell (never read null as offline)."

// deviceFactsDescription is the single wording for the agent-reported
// facts on both device tools, so the two catalogs generated from the live
// registry cannot describe the same object differently.
const deviceFactsDescription = "Devices whose agent reports them also carry `facts`: an agent-reported, informational object with the device's own `timezone` (IANA name, UTC offset, abbreviation), `interfaces` (role to physical interface), `opnsense`/`os` versions and `hostname`. Facts are absent on older agents and on devices that have not connected since upgrading, so treat a missing `facts` as unknown, never as a default."

// registerDeviceTools registers all device-related tools.
func (s *Server) registerDeviceTools() {
	// ndcli.device.list
	s.addTool(&mcp.Tool{
		Name: "ndcli.device.list",
		Description: "List managed firewall devices in an organization with optional filtering. " +
			deviceOnlineDescription + " " + deviceFactsDescription + " " + deviceKeyStateDescription,
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"organization":     organizationProperty(),
				"status":           stringEnumProperty("Filter by device status", []string{"PENDING", "ENABLED", "DISABLED"}),
				"ou":               stringProperty("Filter by organizational unit name"),
				"name":             stringProperty("Filter by name (regex pattern)"),
				"sort_by":          stringProperty("Sort field and direction (e.g., name:asc, created_at:desc)"),
				"page":             intProperty("Page number", 1),
				"per_page":         intProperty("Items per page", 30),
				"heartbeat_after":  stringProperty("Filter by heartbeat after date (e.g., 30m, 2h, 7d or ISO 8601)"),
				"heartbeat_before": stringProperty("Filter by heartbeat before date (e.g., 30m, 2h, 7d or ISO 8601)"),
				"synced_after":     stringProperty("Filter by synced-at after date (e.g., 30m, 2h, 7d or ISO 8601)"),
				"synced_before":    stringProperty("Filter by synced-at before date (e.g., 30m, 2h, 7d or ISO 8601)"),
				"created_after":    stringProperty("Filter by created date after (e.g., 30m, 2h, 7d or ISO 8601)"),
				"created_before":   stringProperty("Filter by created date before (e.g., 30m, 2h, 7d or ISO 8601)"),
				"drift_status":     stringEnumProperty("Filter by drift status. "+models.DriftStatusMeaning, []string{"IN_SYNC", "DRIFT", "NEVER_SYNCED", "UNKNOWN", "ERROR"}),
			},
		},
	}, s.handleDeviceList)

	// ndcli.device.describe
	s.addTool(&mcp.Tool{
		Name: "ndcli.device.describe",
		Description: "Get detailed information about a specific device. " +
			deviceOnlineDescription + " " + deviceFactsDescription + " " + deviceKeyStateDescription,
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"organization": organizationProperty(),
				"device":       stringProperty("Device name"),
			},
			"required": []string{"device"},
		},
	}, s.handleDeviceDescribe)

	// ndcli.device.approve
	s.addTool(&mcp.Tool{
		Name:        "ndcli.device.approve",
		Description: "Approve a pending device to enable management",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"organization": organizationProperty(),
				"device":       stringProperty("Device name to approve"),
			},
			"required": []string{"device"},
		},
	}, s.handleDeviceApprove)

	// ndcli.device.approve_all
	s.addTool(&mcp.Tool{
		Name:        "ndcli.device.approve_all",
		Description: "Approve every PENDING device in the organization. Requires confirm=true to execute; without it, returns a count preview.",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"organization": organizationProperty(),
				"confirm":      confirmProperty(),
			},
		},
	}, s.handleDeviceApproveAll)

	// ndcli.device.rename
	s.addTool(&mcp.Tool{
		Name:        "ndcli.device.rename",
		Description: "Rename a device. Requires confirm=true to execute.",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"organization": organizationProperty(),
				"device":       stringProperty("Current device name"),
				"new_name":     stringProperty("New device name"),
				"confirm":      confirmProperty(),
			},
			"required": []string{"device", "new_name"},
		},
	}, s.handleDeviceRename)

	// ndcli.device.remove. The description carries an explicit "ask the user"
	// clause that other confirm=true tools do not: every other irreversible
	// tool loses a control-plane record, while this one also wipes and
	// uninstalls a remote box the model cannot inspect or restore.
	s.addTool(&mcp.Tool{
		Name: "ndcli.device.remove",
		Description: "Remove a device from management. " + service.DeviceRemoveConsequence +
			" Always ask the user to confirm before calling this with confirm=true. Requires confirm=true to execute.",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"organization": organizationProperty(),
				"device":       stringProperty("Device name to remove"),
				"confirm":      confirmProperty(),
			},
			"required": []string{"device"},
		},
	}, s.handleDeviceRemove)

	// ndcli.device.rebind_token
	s.addTool(&mcp.Tool{
		Name:        "ndcli.device.rebind_token",
		Description: "Issue a one-time signing-key re-bind token for a device. The raw token is returned once and never echoed again. Requires confirm=true.",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"organization": organizationProperty(),
				"device":       stringProperty("Device name"),
				"ttl_seconds":  intProperty("Token validity window in seconds (default 86400, max 604800)", 86400),
				"confirm":      confirmProperty(),
			},
			"required": []string{"device"},
		},
	}, s.handleDeviceRebindToken)

	// ndcli.device.snippets
	s.addTool(&mcp.Tool{
		Name:        "ndcli.device.snippets",
		Description: "Get all configuration snippets that apply to a device. Traverses device → OUs → templates → snippets hierarchy.",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"organization": organizationProperty(),
				"device":       stringProperty("Device name"),
			},
			"required": []string{"device"},
		},
	}, s.handleDeviceSnippets)
}

// deviceListInput mirrors the new (post-service) device list schema. Kept
// local to this file because no other tools_*.go consumes it.
type deviceListInput struct {
	Organization    string `json:"organization,omitempty"`
	Status          string `json:"status,omitempty"`
	OU              string `json:"ou,omitempty"`
	Name            string `json:"name,omitempty"`
	SortBy          string `json:"sort_by,omitempty"`
	Page            int    `json:"page,omitempty"`
	PerPage         int    `json:"per_page,omitempty"`
	HeartbeatAfter  string `json:"heartbeat_after,omitempty"`
	HeartbeatBefore string `json:"heartbeat_before,omitempty"`
	SyncedAfter     string `json:"synced_after,omitempty"`
	SyncedBefore    string `json:"synced_before,omitempty"`
	CreatedAfter    string `json:"created_after,omitempty"`
	CreatedBefore   string `json:"created_before,omitempty"`
	DriftStatus     string `json:"drift_status,omitempty"`
}

type deviceApproveAllInput struct {
	Organization string `json:"organization,omitempty"`
	Confirm      bool   `json:"confirm,omitempty"`
}

type deviceRebindTokenInput struct {
	Organization string `json:"organization,omitempty"`
	Device       string `json:"device"`
	TTLSeconds   int    `json:"ttl_seconds,omitempty"`
	Confirm      bool   `json:"confirm,omitempty"`
}

func (s *Server) handleDeviceList(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if err := s.svc.RequireAuth(); err != nil {
		return s.errorResult(err)
	}

	argsJSON, _ := json.Marshal(req.Params.Arguments)
	input, err := parseInput[deviceListInput](argsJSON)
	if err != nil {
		return s.errorResult(err)
	}

	org, err := s.svc.ResolveOrg(input.Organization)
	if err != nil {
		return s.errorResult(err)
	}

	apiCtx, cancel := contextWithTimeout()
	defer cancel()

	result, err := s.svc.DeviceList(apiCtx, org, service.DeviceListOpts{
		Status:          input.Status,
		OU:              input.OU,
		Name:            input.Name,
		SortBy:          input.SortBy,
		Page:            input.Page,
		PerPage:         input.PerPage,
		HeartbeatAfter:  input.HeartbeatAfter,
		HeartbeatBefore: input.HeartbeatBefore,
		SyncedAfter:     input.SyncedAfter,
		SyncedBefore:    input.SyncedBefore,
		CreatedAfter:    input.CreatedAfter,
		CreatedBefore:   input.CreatedBefore,
		DriftStatus:     input.DriftStatus,
	})
	if err != nil {
		return s.errorResult(err)
	}

	deviceList := make([]map[string]interface{}, 0, len(result.Devices))
	for _, d := range result.Devices {
		deviceList = append(deviceList, deviceSummary(&d))
	}

	return s.successResultWithPagination(map[string]interface{}{
		"devices": deviceList,
	}, result.Page, result.PerPage, result.Total)
}

func (s *Server) handleDeviceDescribe(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if err := s.svc.RequireAuth(); err != nil {
		return s.errorResult(err)
	}
	argsJSON, _ := json.Marshal(req.Params.Arguments)
	input, err := parseInput[DeviceInput](argsJSON)
	if err != nil {
		return s.errorResult(err)
	}
	org, err := s.svc.ResolveOrg(input.Organization)
	if err != nil {
		return s.errorResult(err)
	}

	apiCtx, cancel := contextWithTimeout()
	defer cancel()

	device, err := s.svc.DeviceGet(apiCtx, org, input.Device)
	if err != nil {
		return s.errorResult(err)
	}

	return s.successResult(map[string]interface{}{
		"device": deviceFull(device),
	}, "")
}

func (s *Server) handleDeviceApprove(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if err := s.svc.RequireAuth(); err != nil {
		return s.errorResult(err)
	}
	argsJSON, _ := json.Marshal(req.Params.Arguments)
	input, err := parseInput[DeviceInput](argsJSON)
	if err != nil {
		return s.errorResult(err)
	}
	org, err := s.svc.ResolveOrg(input.Organization)
	if err != nil {
		return s.errorResult(err)
	}

	apiCtx, cancel := contextWithTimeout()
	defer cancel()

	if err := s.svc.DeviceApprove(apiCtx, org, input.Device); err != nil {
		return s.errorResult(err)
	}

	return s.successResult(map[string]interface{}{
		"device": input.Device,
		"action": "approved",
		"status": "ENABLED",
	}, fmt.Sprintf("Device '%s' approved successfully", input.Device))
}

func (s *Server) handleDeviceApproveAll(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if err := s.svc.RequireAuth(); err != nil {
		return s.errorResult(err)
	}
	argsJSON, _ := json.Marshal(req.Params.Arguments)
	input, err := parseInput[deviceApproveAllInput](argsJSON)
	if err != nil {
		return s.errorResult(err)
	}
	org, err := s.svc.ResolveOrg(input.Organization)
	if err != nil {
		return s.errorResult(err)
	}

	apiCtx, cancel := contextWithTimeout()
	defer cancel()

	// Pre-flight: count pending devices for the preview / final report.
	listing, err := s.svc.DeviceList(apiCtx, org, service.DeviceListOpts{
		Status:  models.DeviceStatusPending,
		PerPage: 500,
	})
	if err != nil {
		return s.errorResult(err)
	}
	if len(listing.Devices) == 0 {
		return s.successResult(map[string]interface{}{
			"approved":       0,
			"approved_names": []string{},
			"failed_count":   0,
			"failed":         []map[string]string{},
		}, "No pending devices found")
	}
	if !input.Confirm {
		names := make([]string, 0, len(listing.Devices))
		for _, d := range listing.Devices {
			names = append(names, d.Name)
		}
		return s.previewResult("approve", fmt.Sprintf("%d pending devices: %v", len(names), names))
	}

	// Behind the approval prompt, only the devices the user saw are approved.
	var results []service.DeviceApprovalResult
	if names, ok := approvedDevices(ctx); ok {
		results = s.svc.DeviceApproveEach(apiCtx, org, names)
	} else if results, err = s.svc.DeviceApproveAll(apiCtx, org); err != nil {
		return s.errorResult(err)
	}

	approved := 0
	failed := []map[string]string{}
	approvedNames := []string{}
	for _, r := range results {
		if r.Err != nil {
			entry := map[string]string{
				"device": r.Name,
				"error":  r.Err.Error(),
			}
			if code := service.ErrorCode(r.Err); code != "" {
				entry["code"] = code
			}
			failed = append(failed, entry)
			continue
		}
		approved++
		approvedNames = append(approvedNames, r.Name)
	}

	return s.successResult(map[string]interface{}{
		"approved":       approved,
		"approved_names": approvedNames,
		"failed_count":   len(failed),
		"failed":         failed,
	}, fmt.Sprintf("Approved %d, failed %d", approved, len(failed)))
}

func (s *Server) handleDeviceRename(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if err := s.svc.RequireAuth(); err != nil {
		return s.errorResult(err)
	}
	argsJSON, _ := json.Marshal(req.Params.Arguments)
	input, err := parseInput[DeviceRenameInput](argsJSON)
	if err != nil {
		return s.errorResult(err)
	}
	org, err := s.svc.ResolveOrg(input.Organization)
	if err != nil {
		return s.errorResult(err)
	}
	if !input.Confirm {
		return s.previewResult("rename", fmt.Sprintf("%s → %s", input.Device, input.NewName))
	}

	apiCtx, cancel := contextWithTimeout()
	defer cancel()

	if err := s.svc.DeviceRename(apiCtx, org, input.Device, input.NewName); err != nil {
		return s.errorResult(err)
	}

	return s.successResult(map[string]interface{}{
		"device":   input.Device,
		"new_name": input.NewName,
		"action":   "renamed",
	}, fmt.Sprintf("Device renamed: %s → %s", input.Device, input.NewName))
}

func (s *Server) handleDeviceRemove(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if err := s.svc.RequireAuth(); err != nil {
		return s.errorResult(err)
	}
	argsJSON, _ := json.Marshal(req.Params.Arguments)
	input, err := parseInput[DeviceInput](argsJSON)
	if err != nil {
		return s.errorResult(err)
	}
	org, err := s.svc.ResolveOrg(input.Organization)
	if err != nil {
		return s.errorResult(err)
	}
	if !input.Confirm {
		return s.previewResultWithData("remove", input.Device, map[string]interface{}{
			"consequence": service.DeviceRemoveConsequence,
		})
	}

	apiCtx, cancel := contextWithTimeout()
	defer cancel()

	if err := s.svc.DeviceRemove(apiCtx, org, input.Device); err != nil {
		return s.errorResult(err)
	}

	// The consequence rides on the success payload too: a caller that asked
	// the user out of band and went straight to confirm=true never saw the
	// preview, and still has to be able to tell them what the box will do.
	return s.successResult(map[string]interface{}{
		"device":      input.Device,
		"action":      "removed",
		"consequence": service.DeviceRemoveConsequence,
	}, fmt.Sprintf("Device '%s' removed successfully", input.Device))
}

func (s *Server) handleDeviceRebindToken(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if err := s.svc.RequireAuth(); err != nil {
		return s.errorResult(err)
	}
	argsJSON, _ := json.Marshal(req.Params.Arguments)
	input, err := parseInput[deviceRebindTokenInput](argsJSON)
	if err != nil {
		return s.errorResult(err)
	}
	org, err := s.svc.ResolveOrg(input.Organization)
	if err != nil {
		return s.errorResult(err)
	}
	// Checked before multiplying, and before the preview: a huge ttl_seconds
	// would overflow the duration and could wrap to a sub-second TTL that is
	// sent as 0.
	maxTTL := int(service.MaxRebindTokenTTL / time.Second)
	if input.TTLSeconds < 0 || input.TTLSeconds > maxTTL {
		return s.errorResult(&service.Error{Code: service.CodeInvalidInput, Message: fmt.Sprintf("ttl_seconds must be between 1 and %d (omit it for 86400)", maxTTL)})
	}
	if !input.Confirm {
		return s.previewResult("issue rebind token for", input.Device)
	}
	ttl := time.Duration(input.TTLSeconds) * time.Second
	if input.TTLSeconds == 0 {
		ttl = 24 * time.Hour
	}

	apiCtx, cancel := contextWithTimeout()
	defer cancel()

	parsed, err := s.svc.DeviceRebindToken(apiCtx, org, input.Device, ttl)
	if err != nil {
		return s.errorResult(err)
	}

	return s.successResult(map[string]interface{}{
		"device":          input.Device,
		"bootstrap_token": parsed.BootstrapToken,
		"expires_at":      parsed.ExpiresAt,
		"message":         parsed.Message,
	}, "Rebind token issued. Token is single-use; store securely — it will not be returned again.")
}

func (s *Server) handleDeviceSnippets(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if err := s.svc.RequireAuth(); err != nil {
		return s.errorResult(err)
	}
	argsJSON, _ := json.Marshal(req.Params.Arguments)
	input, err := parseInput[DeviceInput](argsJSON)
	if err != nil {
		return s.errorResult(err)
	}
	org, err := s.svc.ResolveOrg(input.Organization)
	if err != nil {
		return s.errorResult(err)
	}

	apiCtx, cancel := contextWithTimeout()
	defer cancel()

	device, err := s.svc.DeviceGet(apiCtx, org, input.Device)
	if err != nil {
		return s.errorResult(err)
	}

	if len(device.OrganizationalUnits) == 0 {
		return s.successResult(map[string]interface{}{
			"device":   input.Device,
			"ous":      []string{},
			"snippets": []map[string]interface{}{},
			"message":  "Device has no organizational units assigned",
		}, "")
	}

	// OU + template traversal still uses the raw API client until OU/template
	// services land in the next phase. Once they do, this becomes a service-
	// level composite call.
	type snippetInfo struct {
		Name     string
		Type     string
		Priority int
		Template string
		OU       string
	}
	snippetMap := make(map[string]snippetInfo)
	ouTemplates := make(map[string][]string)

	for _, ouName := range device.OrganizationalUnits {
		resp, err := s.apiClient.Get(apiCtx, fmt.Sprintf("/api/v1/organizations/%s/ous/%s", org, ouName), nil)
		if err != nil {
			continue
		}
		var ou models.OrganizationalUnit
		if err := api.ParseResponse(resp, &ou); err != nil {
			continue
		}
		templateNames := make([]string, 0, len(ou.Templates))
		for _, tmpl := range ou.Templates {
			templateNames = append(templateNames, tmpl.Name)
		}
		ouTemplates[ouName] = templateNames

		for _, tmpl := range ou.Templates {
			resp, err := s.apiClient.Get(apiCtx, fmt.Sprintf("/api/v1/organizations/%s/templates/%s", org, tmpl.Name), nil)
			if err != nil {
				continue
			}
			var template models.Template
			if err := api.ParseResponse(resp, &template); err != nil {
				continue
			}
			for _, snip := range template.Snippets {
				if existing, ok := snippetMap[snip.Name]; !ok || snip.Priority < existing.Priority {
					snippetMap[snip.Name] = snippetInfo{
						Name:     snip.Name,
						Type:     snip.Type,
						Priority: snip.Priority,
						Template: tmpl.Name,
						OU:       ouName,
					}
				}
			}
		}
	}

	snippetList := make([]map[string]interface{}, 0, len(snippetMap))
	for _, snip := range snippetMap {
		snippetList = append(snippetList, map[string]interface{}{
			"name":     snip.Name,
			"type":     snip.Type,
			"priority": snip.Priority,
			"template": snip.Template,
			"ou":       snip.OU,
		})
	}

	return s.successResult(map[string]interface{}{
		"device":       input.Device,
		"ous":          device.OrganizationalUnits,
		"ou_templates": ouTemplates,
		"snippets":     snippetList,
		"total":        len(snippetList),
	}, "")
}

// deviceSummary is the compact device representation used in list responses.
//
// These handlers build their map by hand rather than marshalling
// models.Device, so a new field on the model does NOT reach the MCP surface
// on its own — it has to be added here and in deviceFull, or the CLI's json
// formatter shows it and the MCP caller never sees it.
func deviceSummary(d *models.Device) map[string]interface{} {
	m := map[string]interface{}{
		"name":                 d.Name,
		"uuid":                 d.UUID,
		"status":               d.Status,
		"organizational_units": d.OrganizationalUnits,
		"online":               d.Online,
		"heartbeat":            d.Heartbeat,
		"synced_at":            d.SyncedAt,
		"drift_status":         d.DriftStatus,
		"drift_checked_at":     d.DriftCheckedAt,
		"created_at":           d.CreatedAt,
	}
	addDeviceFacts(m, d)
	addDeviceKeyState(m, d)
	return m
}

// addDeviceKeyState attaches the key mismatch flag, only for a device the
// control plane flags: absent fields mean nothing is known to be wrong.
func addDeviceKeyState(m map[string]interface{}, d *models.Device) {
	if !d.HasKeyMismatch() {
		return
	}
	m["key_state"] = d.KeyState
	if d.KeyStateDetail != nil {
		m["key_state_detail"] = d.KeyStateDetail
	}
	m["rebind_hint"] = "Issue a rebind token with ndcli.device.rebind_token for device '" + d.Name + "', then a human must paste it into the device's OPNsense 'Re-bind Token' field (Show Advanced) and re-approve the device (ndcli.device.approve). No MCP tool performs the paste."
}

// addDeviceFacts attaches the agent-reported facts, and only when the device
// reports some. The whole map goes through untouched, unknown keys included:
// the caller is a model, and a fact this binary has no accessor for is still
// something it can read.
func addDeviceFacts(m map[string]interface{}, d *models.Device) {
	if d.HasFacts() {
		m["facts"] = d.Facts
	}
}

// deviceFull is the detailed device representation used in describe responses.
func deviceFull(d *models.Device) map[string]interface{} {
	m := map[string]interface{}{
		"name":                 d.Name,
		"uuid":                 d.UUID,
		"status":               d.Status,
		"organization":         d.Organization,
		"organizational_units": d.OrganizationalUnits,
		"online":               d.Online,
		"heartbeat":            d.Heartbeat,
		"synced_at":            d.SyncedAt,
		"synced_hash":          d.SyncedHash,
		"drift_status":         d.DriftStatus,
		"drift_checked_at":     d.DriftCheckedAt,
		"created_at":           d.CreatedAt,
	}
	addDeviceFacts(m, d)
	addDeviceKeyState(m, d)
	return m
}
