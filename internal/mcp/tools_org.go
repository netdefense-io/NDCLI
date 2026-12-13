package mcp

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/netdefense-io/NDCLI/internal/models"
	"github.com/netdefense-io/NDCLI/internal/service"
)

type orgListInput struct {
	SortBy  string `json:"sort_by,omitempty"`
	Name    string `json:"name,omitempty"`
	Role    string `json:"role,omitempty"`
	Status  string `json:"status,omitempty"`
	Page    int    `json:"page,omitempty"`
	PerPage int    `json:"per_page,omitempty"`
}

type orgNameInput struct {
	Name    string `json:"name"`
	Confirm bool   `json:"confirm,omitempty"`
}

type orgCreateInput struct {
	Name        string `json:"name"`
	DisplayName string `json:"display_name,omitempty"`
	Description string `json:"description,omitempty"`
}

type orgSetUnverifiedReposInput struct {
	Organization string `json:"organization,omitempty"`
	Allow        *bool  `json:"allow"`
	Confirm      bool   `json:"confirm"`
}

type orgSetConnectTransportInput struct {
	Organization string `json:"organization,omitempty"`
	Transport    string `json:"transport"`
	Relay        string `json:"relay,omitempty"`
	ClearRelay   bool   `json:"clear_relay,omitempty"`
	Confirm      bool   `json:"confirm"`
}

// connectTransportMeaning is what the two transports are, shared by the two
// tools' descriptions.
const connectTransportMeaning = "The transports are relay-legacy (the websocket relay) and direct-peer (direct-peer + encrypted relay: " +
	"end-to-end encrypted between the connecting program and the device, peer to peer when the networks allow it and through an encrypted relay otherwise). " +
	"The server chooses each session's transport from this setting; a session of an organization set to direct-peer still runs on the websocket relay " +
	"when the device's agent or the connecting program cannot run direct-peer, and reports why. "

// unverifiedReposDescription is what ndcli.org.set_unverified_repos does, who
// may call it, and what follows each way.
const unverifiedReposDescription = "Allow or forbid the organization's software policies to use unverified software sources " +
	"(allow_unverified_repos): package repositories with signature type none or a non-https URL, and every external package, " +
	"which pkg add installs with no signature check whatever its URL. Allowing it lets a policy install anything " +
	"on every device it reaches; forbidding it makes devices stop using such sources at their next sync. " +
	"It is not the only control: a repository or external package reaches devices only once a superuser has added it or saved the policy that holds it, " +
	"and a firewall can refuse every custom source locally (the Refuse Custom Software Sources setting of its NetDefense agent). " +
	"Only a superuser of the organization may change it, from an interactive login: a personal access token is refused. " +
	"Returns a preview unless confirm=true. ndcli.org.describe shows the current value."

type orgSetDefaultOUInput struct {
	Organization string `json:"organization,omitempty"`
	OU           string `json:"ou"`
}

type orgInviteSendInput struct {
	Organization string `json:"organization,omitempty"`
	Email        string `json:"email"`
	Role         string `json:"role,omitempty"`
}

type orgInviteOrgInput struct {
	OrgName string `json:"organization"`
	Confirm bool   `json:"confirm,omitempty"`
}

type orgInviteRevokeInput struct {
	Organization string `json:"organization,omitempty"`
	Email        string `json:"email"`
	Confirm      bool   `json:"confirm,omitempty"`
}

type orgAccountListInput struct {
	Organization string `json:"organization,omitempty"`
}

type orgAccountDisableInput struct {
	Organization string `json:"organization,omitempty"`
	Email        string `json:"email"`
	Remove       bool   `json:"remove,omitempty"`
	Confirm      bool   `json:"confirm,omitempty"`
}

type orgAccountEnableInput struct {
	Organization string `json:"organization,omitempty"`
	Email        string `json:"email"`
}

type orgAccountRoleInput struct {
	Organization string `json:"organization,omitempty"`
	Email        string `json:"email"`
	Role         string `json:"role"`
}

// registerOrgTools registers every organization-level tool.
func (s *Server) registerOrgTools() {
	s.addTool(&mcp.Tool{
		Name:        "ndcli.org.list",
		Description: "List organizations the caller can access, with optional filters.",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"sort_by":  stringProperty("Sort field and direction (default name:asc)"),
				"name":     stringProperty("Filter by name (regex)"),
				"role":     stringEnumProperty("Filter by role", []string{"SU", "RW", "RO", "superuser", "readwrite", "readonly"}),
				"status":   stringEnumProperty("Filter by membership status", []string{"ENABLED", "DISABLED", "INVITED", "DECLINED"}),
				"page":     intProperty("Page number", 1),
				"per_page": intProperty("Items per page", 30),
			},
		},
	}, s.handleOrgList)

	s.addTool(&mcp.Tool{
		Name: "ndcli.org.describe",
		Description: "Get full details for a single organization, including device/member counts. " +
			"It does not return the agent token: a token registers devices, so the user reads it with `ndcli org describe`. " +
			"allow_unverified_repos says whether its software policies may use unsigned or non-https repositories and external packages " +
			"(ndcli.org.set_unverified_repos); null when it could not be read.",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"name": stringProperty("Organization name"),
			},
			"required": []string{"name"},
		},
	}, s.handleOrgDescribe)

	s.addTool(&mcp.Tool{
		Name:        "ndcli.org.create",
		Description: "Create a new organization. Returns the agent token in the response — surface it to the user once and do not log it.",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"name":         stringProperty("Organization name (must be unique)"),
				"display_name": stringProperty("Optional human-friendly display name"),
				"description":  stringProperty("Optional description"),
			},
			"required": []string{"name"},
		},
	}, s.handleOrgCreate)

	s.addTool(&mcp.Tool{
		Name:        "ndcli.org.delete",
		Description: "Permanently delete an organization. Refused with HAS_DEPENDENCIES while it has active OUs other than its default; data.blocking_resources lists them and data.blocking_count counts them. Requires confirm=true. Cannot be undone.",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"name":    stringProperty("Organization name"),
				"confirm": confirmProperty(),
			},
			"required": []string{"name"},
		},
	}, s.handleOrgDelete)

	s.addTool(&mcp.Tool{
		Name: "ndcli.org.quota",
		Description: "Show the plan limits and current usage for an organization, and which plan features it has: " +
			"backup_enabled, remoteadmin_enabled and firmware_tracks_enabled. Check firmware_tracks_enabled before using the " +
			"ndcli.firmware.* tools: on a plan without it they answer FEATURE_NOT_AVAILABLE, reads included, unless the " +
			"organization already has a firmware configuration, whose reads keep answering and which can still be wound " +
			"down (see ndcli.firmware.config_show).",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"name": stringProperty("Organization name"),
			},
			"required": []string{"name"},
		},
	}, s.handleOrgQuota)

	s.addTool(&mcp.Tool{
		Name:        "ndcli.org.set_default_ou",
		Description: "Set the OU new devices land in by default for an organization.",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"organization": organizationProperty(),
				"ou":           stringProperty("OU name"),
			},
			"required": []string{"ou"},
		},
	}, s.handleOrgSetDefaultOU)

	s.addTool(&mcp.Tool{
		Name: "ndcli.org.connect_transport",
		Description: "Read which transport the organization's remote sessions (ndcli device connect, the console tools) run on. " + connectTransportMeaning +
			"Returns connect_transport, connect_relay (the relay direct-peer sessions meet on, null when none is chosen), relays (the relays the server offers) " +
			"and direct_peer_available (false when this server has direct-peer switched off or offers no relay). SERVER_TOO_OLD when the server predates the choice.",
		InputSchema: map[string]interface{}{
			"type":       "object",
			"properties": map[string]interface{}{"organization": organizationProperty()},
		},
	}, s.handleOrgConnectTransport)

	s.addTool(&mcp.Tool{
		Name: "ndcli.org.set_connect_transport",
		Description: "Set which transport the organization's remote sessions run on. " + connectTransportMeaning +
			"direct-peer needs a relay: relay is an id from ndcli.org.connect_transport, and without it the relay already chosen is kept. " +
			"Only a superuser of the organization may change it, from an interactive login: a personal access token is refused. " +
			"The change applies to the next session; open sessions keep running. Previews unless confirm=true.",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"organization": organizationProperty(),
				"transport":    stringEnumProperty("The transport of the organization's next remote sessions", models.ConnectTransports),
				"relay":        stringProperty("Relay id for direct-peer sessions; omit to keep the one already chosen"),
				"clear_relay":  boolProperty("true to remove the chosen relay, which only relay-legacy allows; not together with relay"),
				"confirm":      confirmProperty(),
			},
			"required": []string{"transport"},
		},
	}, s.handleOrgSetConnectTransport)

	s.addTool(&mcp.Tool{
		Name:        "ndcli.org.set_unverified_repos",
		Description: unverifiedReposDescription,
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"organization": organizationProperty(),
				"allow":        boolProperty("true to allow unsigned or non-https repositories and external packages, false to forbid them"),
				"confirm":      confirmProperty(),
			},
			"required": []string{"allow"},
		},
	}, s.handleOrgSetUnverifiedRepos)

	s.addTool(&mcp.Tool{
		Name:        "ndcli.org.invite_send",
		Description: "Invite a user to join the organization at a given role.",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"organization": organizationProperty(),
				"email":        stringProperty("Invitee email address"),
				"role":         stringEnumProperty("Role (default RO)", []string{"SU", "RW", "RO", "superuser", "readwrite", "readonly"}),
			},
			"required": []string{"email"},
		},
	}, s.handleOrgInviteSend)

	s.addTool(&mcp.Tool{
		Name:        "ndcli.org.invite_list",
		Description: "List the caller's pending invitations (received and, for superusers, sent).",
		InputSchema: map[string]interface{}{
			"type":       "object",
			"properties": map[string]interface{}{},
		},
	}, s.handleOrgInviteList)

	s.addTool(&mcp.Tool{
		Name:        "ndcli.org.invite_accept",
		Description: "Accept a pending invitation to join an organization.",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"organization": stringProperty("Organization name"),
			},
			"required": []string{"organization"},
		},
	}, s.handleOrgInviteAccept)

	s.addTool(&mcp.Tool{
		Name:        "ndcli.org.invite_decline",
		Description: "Decline a pending invitation. Requires confirm=true.",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"organization": stringProperty("Organization name"),
				"confirm":      confirmProperty(),
			},
			"required": []string{"organization"},
		},
	}, s.handleOrgInviteDecline)

	s.addTool(&mcp.Tool{
		Name:        "ndcli.org.invite_revoke",
		Description: "Revoke a pending invitation previously sent to an email. Requires confirm=true.",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"organization": organizationProperty(),
				"email":        stringProperty("Invitee email address"),
				"confirm":      confirmProperty(),
			},
			"required": []string{"email"},
		},
	}, s.handleOrgInviteRevoke)

	s.addTool(&mcp.Tool{
		Name:        "ndcli.org.account_list",
		Description: "List user accounts in an organization.",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"organization": organizationProperty(),
			},
		},
	}, s.handleOrgAccountList)

	s.addTool(&mcp.Tool{
		Name:        "ndcli.org.account_disable",
		Description: "Disable an account, optionally removing it permanently. remove=true cannot be re-enabled. Requires confirm=true.",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"organization": organizationProperty(),
				"email":        stringProperty("Account email"),
				"remove":       boolProperty("Permanently remove the account from the org (irreversible)"),
				"confirm":      confirmProperty(),
			},
			"required": []string{"email"},
		},
	}, s.handleOrgAccountDisable)

	s.addTool(&mcp.Tool{
		Name:        "ndcli.org.account_enable",
		Description: "Re-enable a previously disabled account.",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"organization": organizationProperty(),
				"email":        stringProperty("Account email"),
			},
			"required": []string{"email"},
		},
	}, s.handleOrgAccountEnable)

	s.addTool(&mcp.Tool{
		Name:        "ndcli.org.account_set_role",
		Description: "Change a user's role within the organization.",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"organization": organizationProperty(),
				"email":        stringProperty("Account email"),
				"role":         stringEnumProperty("Role", []string{"SU", "RW", "RO", "superuser", "readwrite", "readonly"}),
			},
			"required": []string{"email", "role"},
		},
	}, s.handleOrgAccountSetRole)
}

func (s *Server) handleOrgList(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if err := s.svc.RequireAuth(); err != nil {
		return s.errorResult(err)
	}
	argsJSON, _ := json.Marshal(req.Params.Arguments)
	input, err := parseInput[orgListInput](argsJSON)
	if err != nil {
		return s.errorResult(err)
	}

	apiCtx, cancel := contextWithTimeout()
	defer cancel()

	result, err := s.svc.OrgList(apiCtx, service.OrgListOpts{
		SortBy:  input.SortBy,
		Name:    input.Name,
		Role:    input.Role,
		Status:  input.Status,
		Page:    input.Page,
		PerPage: input.PerPage,
	})
	if err != nil {
		return s.errorResult(err)
	}

	items := make([]map[string]interface{}, 0, len(result.Orgs))
	for _, o := range result.Orgs {
		items = append(items, orgSummary(&o))
	}
	return s.successResultWithPagination(map[string]interface{}{
		"organizations": items,
	}, result.Page, result.PerPage, result.Total)
}

func (s *Server) handleOrgDescribe(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if err := s.svc.RequireAuth(); err != nil {
		return s.errorResult(err)
	}
	argsJSON, _ := json.Marshal(req.Params.Arguments)
	input, err := parseInput[orgNameInput](argsJSON)
	if err != nil {
		return s.errorResult(err)
	}

	apiCtx, cancel := contextWithTimeout()
	defer cancel()

	org, err := s.svc.OrgDescribe(apiCtx, input.Name)
	if err != nil {
		return s.errorResult(err)
	}
	full := orgFull(org)
	full["allow_unverified_repos"] = org.AllowUnverifiedRepos
	return s.successResult(map[string]interface{}{
		"organization": full,
	}, "")
}

func (s *Server) handleOrgSetUnverifiedRepos(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if err := s.svc.RequireAuth(); err != nil {
		return s.errorResult(err)
	}
	argsJSON, _ := json.Marshal(req.Params.Arguments)
	input, err := parseInput[orgSetUnverifiedReposInput](argsJSON)
	if err != nil {
		return s.errorResult(err)
	}
	if input.Allow == nil {
		return s.errorResult(&service.Error{Code: service.CodeInvalidInput, Message: "allow is required: true to allow unverified repositories, false to forbid them"})
	}
	org, err := s.svc.ResolveOrg(input.Organization)
	if err != nil {
		return s.errorResult(err)
	}
	allow := *input.Allow
	verb, action := "forbid", "forbidden"
	note := "Devices then stop installing from unsigned or non-https repositories and external packages at their next sync."
	if allow {
		verb, action = "allow", "allowed"
		note = "Its software policies may then install from unsigned or non-https repositories and external packages on every device they reach."
	}
	if !input.Confirm {
		return s.previewResultWithNote(verb+" unverified repositories in", org, note,
			map[string]interface{}{"allow_unverified_repos": allow})
	}

	apiCtx, cancel := contextWithTimeout()
	defer cancel()

	if err := s.svc.OrgSetUnverifiedRepos(apiCtx, org, allow); err != nil {
		return s.errorResult(err)
	}
	return s.successResult(map[string]interface{}{
		"organization":           org,
		"allow_unverified_repos": allow,
		"action":                 action,
	}, fmt.Sprintf("Unverified repositories %s in '%s'", action, org))
}

func (s *Server) handleOrgCreate(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if err := s.svc.RequireAuth(); err != nil {
		return s.errorResult(err)
	}
	argsJSON, _ := json.Marshal(req.Params.Arguments)
	input, err := parseInput[orgCreateInput](argsJSON)
	if err != nil {
		return s.errorResult(err)
	}

	apiCtx, cancel := contextWithTimeout()
	defer cancel()

	org, err := s.svc.OrgCreate(apiCtx, input.Name, input.DisplayName, input.Description)
	if err != nil {
		return s.errorResult(err)
	}
	return s.successResult(map[string]interface{}{
		"organization":  orgFull(org),
		"action":        "created",
		"agent_token":   org.Token,
		"token_warning": models.AgentTokenWarning,
	}, fmt.Sprintf("Organization '%s' created", input.Name))
}

func (s *Server) handleOrgDelete(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if err := s.svc.RequireAuth(); err != nil {
		return s.errorResult(err)
	}
	argsJSON, _ := json.Marshal(req.Params.Arguments)
	input, err := parseInput[orgNameInput](argsJSON)
	if err != nil {
		return s.errorResult(err)
	}
	if !input.Confirm {
		return s.previewResult("delete organization (irreversible)", input.Name)
	}

	apiCtx, cancel := contextWithTimeout()
	defer cancel()

	if err := s.svc.OrgDelete(apiCtx, input.Name); err != nil {
		if blocked, ok := service.DeleteBlockers(err); ok {
			return s.errorResultWithData(err, map[string]interface{}{
				"blocking_resources": blocked.Names,
				"blocking_count":     blocked.Count,
			})
		}
		return s.errorResult(err)
	}
	return s.successResult(map[string]interface{}{
		"name":   input.Name,
		"action": "deleted",
	}, fmt.Sprintf("Organization '%s' deleted", input.Name))
}

func (s *Server) handleOrgQuota(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if err := s.svc.RequireAuth(); err != nil {
		return s.errorResult(err)
	}
	argsJSON, _ := json.Marshal(req.Params.Arguments)
	input, err := parseInput[orgNameInput](argsJSON)
	if err != nil {
		return s.errorResult(err)
	}

	apiCtx, cancel := contextWithTimeout()
	defer cancel()

	q, err := s.svc.OrgQuota(apiCtx, input.Name)
	if err != nil {
		return s.errorResult(err)
	}
	return s.successResult(map[string]interface{}{
		"quota": q,
	}, "")
}

func (s *Server) handleOrgSetDefaultOU(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if err := s.svc.RequireAuth(); err != nil {
		return s.errorResult(err)
	}
	argsJSON, _ := json.Marshal(req.Params.Arguments)
	input, err := parseInput[orgSetDefaultOUInput](argsJSON)
	if err != nil {
		return s.errorResult(err)
	}
	org, err := s.svc.ResolveOrg(input.Organization)
	if err != nil {
		return s.errorResult(err)
	}

	apiCtx, cancel := contextWithTimeout()
	defer cancel()

	if err := s.svc.OrgSetDefaultOU(apiCtx, org, input.OU); err != nil {
		return s.errorResult(err)
	}
	return s.successResult(map[string]interface{}{
		"organization": org,
		"default_ou":   input.OU,
	}, fmt.Sprintf("Default OU for '%s' set to '%s'", org, input.OU))
}

func (s *Server) handleOrgInviteSend(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if err := s.svc.RequireAuth(); err != nil {
		return s.errorResult(err)
	}
	argsJSON, _ := json.Marshal(req.Params.Arguments)
	input, err := parseInput[orgInviteSendInput](argsJSON)
	if err != nil {
		return s.errorResult(err)
	}
	org, err := s.svc.ResolveOrg(input.Organization)
	if err != nil {
		return s.errorResult(err)
	}
	role := input.Role
	if role == "" {
		role = "RO"
	}
	// Report the role the service sends, not the spelling given.
	if canonical, err := service.NormalizeRole(role); err == nil {
		role = canonical
	}

	apiCtx, cancel := contextWithTimeout()
	defer cancel()

	if err := s.svc.OrgInviteSend(apiCtx, org, input.Email, role); err != nil {
		return s.errorResult(err)
	}
	return s.successResult(map[string]interface{}{
		"organization": org,
		"email":        input.Email,
		"role":         role,
		"action":       "invited",
	}, fmt.Sprintf("Invitation sent to %s", input.Email))
}

func (s *Server) handleOrgInviteList(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if err := s.svc.RequireAuth(); err != nil {
		return s.errorResult(err)
	}

	apiCtx, cancel := contextWithTimeout()
	defer cancel()

	result, err := s.svc.OrgInviteList(apiCtx)
	if err != nil {
		return s.errorResult(err)
	}
	return s.successResult(map[string]interface{}{
		"received": result.Received,
		"sent":     result.Sent,
	}, "")
}

func (s *Server) handleOrgInviteAccept(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if err := s.svc.RequireAuth(); err != nil {
		return s.errorResult(err)
	}
	argsJSON, _ := json.Marshal(req.Params.Arguments)
	input, err := parseInput[orgInviteOrgInput](argsJSON)
	if err != nil {
		return s.errorResult(err)
	}

	apiCtx, cancel := contextWithTimeout()
	defer cancel()

	if err := s.svc.OrgInviteAccept(apiCtx, input.OrgName); err != nil {
		return s.errorResult(err)
	}
	return s.successResult(map[string]interface{}{
		"organization": input.OrgName,
		"action":       "accepted",
	}, fmt.Sprintf("Invitation to %s accepted", input.OrgName))
}

func (s *Server) handleOrgInviteDecline(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if err := s.svc.RequireAuth(); err != nil {
		return s.errorResult(err)
	}
	argsJSON, _ := json.Marshal(req.Params.Arguments)
	input, err := parseInput[orgInviteOrgInput](argsJSON)
	if err != nil {
		return s.errorResult(err)
	}
	if !input.Confirm {
		return s.previewResult("decline invitation to", input.OrgName)
	}

	apiCtx, cancel := contextWithTimeout()
	defer cancel()

	if err := s.svc.OrgInviteDecline(apiCtx, input.OrgName); err != nil {
		return s.errorResult(err)
	}
	return s.successResult(map[string]interface{}{
		"organization": input.OrgName,
		"action":       "declined",
	}, fmt.Sprintf("Invitation to %s declined", input.OrgName))
}

func (s *Server) handleOrgInviteRevoke(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if err := s.svc.RequireAuth(); err != nil {
		return s.errorResult(err)
	}
	argsJSON, _ := json.Marshal(req.Params.Arguments)
	input, err := parseInput[orgInviteRevokeInput](argsJSON)
	if err != nil {
		return s.errorResult(err)
	}
	org, err := s.svc.ResolveOrg(input.Organization)
	if err != nil {
		return s.errorResult(err)
	}
	if !input.Confirm {
		return s.previewResult("revoke invitation for", input.Email)
	}

	apiCtx, cancel := contextWithTimeout()
	defer cancel()

	if err := s.svc.OrgInviteRevoke(apiCtx, org, input.Email); err != nil {
		return s.errorResult(err)
	}
	return s.successResult(map[string]interface{}{
		"organization": org,
		"email":        input.Email,
		"action":       "revoked",
	}, fmt.Sprintf("Invitation to %s revoked", input.Email))
}

func (s *Server) handleOrgAccountList(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if err := s.svc.RequireAuth(); err != nil {
		return s.errorResult(err)
	}
	argsJSON, _ := json.Marshal(req.Params.Arguments)
	input, err := parseInput[orgAccountListInput](argsJSON)
	if err != nil {
		return s.errorResult(err)
	}
	org, err := s.svc.ResolveOrg(input.Organization)
	if err != nil {
		return s.errorResult(err)
	}

	apiCtx, cancel := contextWithTimeout()
	defer cancel()

	result, err := s.svc.OrgAccountList(apiCtx, org)
	if err != nil {
		return s.errorResult(err)
	}
	accounts := make([]map[string]interface{}, 0, len(result.Accounts))
	for _, a := range result.Accounts {
		accounts = append(accounts, accountSummary(&a))
	}
	return s.successResult(map[string]interface{}{
		"organization": org,
		"accounts":     accounts,
		"quota":        result.Quota,
	}, "")
}

func (s *Server) handleOrgAccountDisable(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if err := s.svc.RequireAuth(); err != nil {
		return s.errorResult(err)
	}
	argsJSON, _ := json.Marshal(req.Params.Arguments)
	input, err := parseInput[orgAccountDisableInput](argsJSON)
	if err != nil {
		return s.errorResult(err)
	}
	org, err := s.svc.ResolveOrg(input.Organization)
	if err != nil {
		return s.errorResult(err)
	}
	if !input.Confirm {
		action := "disable"
		if input.Remove {
			action = "permanently remove"
		}
		return s.previewResult(fmt.Sprintf("%s account", action), fmt.Sprintf("%s in %s", input.Email, org))
	}

	apiCtx, cancel := contextWithTimeout()
	defer cancel()

	if err := s.svc.OrgAccountDisable(apiCtx, org, input.Email, input.Remove); err != nil {
		return s.errorResult(err)
	}
	action := "disabled"
	if input.Remove {
		action = "removed"
	}
	return s.successResult(map[string]interface{}{
		"organization": org,
		"email":        input.Email,
		"action":       action,
	}, fmt.Sprintf("Account %s %s", input.Email, action))
}

func (s *Server) handleOrgAccountEnable(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if err := s.svc.RequireAuth(); err != nil {
		return s.errorResult(err)
	}
	argsJSON, _ := json.Marshal(req.Params.Arguments)
	input, err := parseInput[orgAccountEnableInput](argsJSON)
	if err != nil {
		return s.errorResult(err)
	}
	org, err := s.svc.ResolveOrg(input.Organization)
	if err != nil {
		return s.errorResult(err)
	}

	apiCtx, cancel := contextWithTimeout()
	defer cancel()

	if err := s.svc.OrgAccountEnable(apiCtx, org, input.Email); err != nil {
		return s.errorResult(err)
	}
	return s.successResult(map[string]interface{}{
		"organization": org,
		"email":        input.Email,
		"action":       "enabled",
	}, fmt.Sprintf("Account %s enabled", input.Email))
}

func (s *Server) handleOrgAccountSetRole(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if err := s.svc.RequireAuth(); err != nil {
		return s.errorResult(err)
	}
	argsJSON, _ := json.Marshal(req.Params.Arguments)
	input, err := parseInput[orgAccountRoleInput](argsJSON)
	if err != nil {
		return s.errorResult(err)
	}
	org, err := s.svc.ResolveOrg(input.Organization)
	if err != nil {
		return s.errorResult(err)
	}

	apiCtx, cancel := contextWithTimeout()
	defer cancel()

	if err := s.svc.OrgAccountSetRole(apiCtx, org, input.Email, input.Role); err != nil {
		return s.errorResult(err)
	}
	canonical, _ := service.NormalizeRole(input.Role)
	return s.successResult(map[string]interface{}{
		"organization": org,
		"email":        input.Email,
		"role":         canonical,
	}, fmt.Sprintf("Role set to %s for %s", canonical, input.Email))
}

func orgSummary(o *models.Organization) map[string]interface{} {
	return map[string]interface{}{
		"name":         o.Name,
		"display_name": o.DisplayName,
		"description":  o.Description,
		"status":       o.Status,
		"role":         o.GetRole(),
		"default_ou":   o.GetDefaultOU(),
		"plan":         o.GetPlan(),
		"created_at":   o.CreatedAt,
	}
}

func orgFull(o *models.Organization) map[string]interface{} {
	full := orgSummary(o)
	full["device_count"] = o.DeviceCount
	full["member_count"] = o.MemberCount
	full["member_counts_by_role"] = o.MemberCountsByRole
	full["member_counts_by_status"] = o.MemberCountsByStatus
	full["owners"] = o.Owners
	return full
}

func accountSummary(a *models.Account) map[string]interface{} {
	return map[string]interface{}{
		"email":      a.Email,
		"name":       a.Name,
		"role":       a.Role,
		"status":     a.Status,
		"created_at": a.CreatedAt,
		"last_login": a.LastLogin,
	}
}

// connectTransportData is the setting as both tools return it: the keys of
// the CLI's -f json.
func connectTransportData(t *models.OrgConnectTransport) map[string]interface{} {
	return map[string]interface{}{
		"organization_name":     t.OrganizationName,
		"connect_transport":     t.ConnectTransport,
		"connect_relay":         t.ConnectRelay,
		"relays":                t.Relays,
		"direct_peer_available": t.DirectPeerAvailable,
	}
}

func (s *Server) handleOrgConnectTransport(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if err := s.svc.RequireAuth(); err != nil {
		return s.errorResult(err)
	}
	argsJSON, _ := json.Marshal(req.Params.Arguments)
	input, err := parseInput[struct {
		Organization string `json:"organization,omitempty"`
	}](argsJSON)
	if err != nil {
		return s.errorResult(err)
	}
	org, err := s.svc.ResolveOrg(input.Organization)
	if err != nil {
		return s.errorResult(err)
	}
	apiCtx, cancel := contextWithTimeout()
	defer cancel()
	setting, err := s.svc.OrgConnectTransport(apiCtx, org)
	if err != nil {
		return s.errorResult(err)
	}
	return s.successResult(connectTransportData(setting), "")
}

func (s *Server) handleOrgSetConnectTransport(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if err := s.svc.RequireAuth(); err != nil {
		return s.errorResult(err)
	}
	argsJSON, _ := json.Marshal(req.Params.Arguments)
	input, err := parseInput[orgSetConnectTransportInput](argsJSON)
	if err != nil {
		return s.errorResult(err)
	}
	if input.Transport != models.ConnectTransportRelayLegacy && input.Transport != models.ConnectTransportDirectPeer {
		return s.errorResult(&service.Error{Code: service.CodeInvalidInput, Message: "transport is required: relay-legacy (the websocket relay) or direct-peer (direct-peer + encrypted relay)"})
	}
	if input.Relay != "" && input.ClearRelay {
		return s.errorResult(&service.Error{Code: service.CodeInvalidInput, Message: "name a relay or clear it, not both"})
	}
	org, err := s.svc.ResolveOrg(input.Organization)
	if err != nil {
		return s.errorResult(err)
	}
	if !input.Confirm {
		note := "Its next remote sessions then run on the websocket relay, without end-to-end encryption; open sessions keep running."
		if input.Transport == models.ConnectTransportDirectPeer {
			note = "Its next remote sessions then run on direct-peer + encrypted relay where the device's agent can; open sessions keep running."
		}
		extra := map[string]interface{}{"connect_transport": input.Transport}
		if input.Relay != "" {
			extra["connect_relay"] = input.Relay
		}
		if input.ClearRelay {
			extra["connect_relay"] = nil
		}
		return s.previewResultWithNote("set the remote-session transport to "+input.Transport+" in", org, note, extra)
	}
	apiCtx, cancel := contextWithTimeout()
	defer cancel()
	setting, err := s.svc.OrgSetConnectTransport(apiCtx, org, input.Transport, input.Relay, input.ClearRelay)
	if err != nil {
		return s.errorResult(err)
	}
	data := connectTransportData(setting)
	data["action"] = "set"
	return s.successResult(data, fmt.Sprintf("Remote sessions of '%s' now run on %s", org, models.ConnectTransportName(setting.ConnectTransport)))
}
