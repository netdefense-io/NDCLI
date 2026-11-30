package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/netdefense-io/NDCLI/internal/models"
	"github.com/netdefense-io/NDCLI/internal/service"
)

// A high-impact tool runs only after the user approves the exact call in a
// prompt the client shows them (MCP elicitation). The model cannot answer it:
// no argument and no second call releases the gate. A client that cannot
// show the prompt gets APPROVAL_UNAVAILABLE and the ndcli command a human can
// run instead.

// approvalNote ends the description of every gated tool.
const approvalNote = "Before it acts, the server asks the user to approve the exact call in a prompt from the MCP client; " +
	"the call fails with APPROVAL_DECLINED when the user declines, APPROVAL_UNAVAILABLE when the client cannot ask, and APPROVAL_STALE when what it acts on changed while the user was asked. Never retry a declined call unless the user asks."

// approvalGate describes the approval one tool needs.
type approvalGate struct {
	// command is the ndcli command that does the same, for a client that
	// cannot ask the user.
	command string
	// describe returns the lines the user approves, built from facts the
	// server looked up where it can, or ok=false when this call needs no
	// approval: a preview (confirm not true), or a ticket write that attaches
	// no local file. devices, when not nil, are the only devices the call may
	// act on (approve_all), with or without a prompt: the handler reads them
	// with approvedDevices.
	describe func(s *Server, ctx context.Context, args json.RawMessage) (lines []string, devices []string, ok bool, err error)
}

// approvalGates lists the tools that need the user's approval.
var approvalGates = map[string]approvalGate{
	"ndcli.device.approve":     {command: "ndcli device approve", describe: describeDeviceApprove},
	"ndcli.device.approve_all": {command: "ndcli device approve-all", describe: describeDeviceApproveAll},
	"ndcli.device.remove":      {command: "ndcli device remove", describe: describeDeviceRemove},
	"ndcli.device.console_open": {command: "ndcli device connect", describe: describeFields("Open a root shell session on a device",
		false, field{"organization", "Organization"}, field{"device", "Device"})},
	"ndcli.run.poweroff": {command: "ndcli run poweroff", describe: describeRun("Power off")},
	"ndcli.run.restart":  {command: "ndcli run restart", describe: describeRun("Restart")},
	"ndcli.template.add_snippet": {command: "ndcli template add-snippet", describe: describeFields("Attach a snippet to a template",
		false, field{"organization", "Organization"}, field{"template", "Template"}, field{"snippet", "Snippet"})},
	"ndcli.template.add_software": {command: "ndcli template add-software", describe: describeFields("Attach a software policy to a template",
		true, field{"organization", "Organization"}, field{"template", "Template"}, field{"software_policy_name", "Software policy"})},
	"ndcli.ou.add_device": {command: "ndcli ou add-device", describe: describeFields("Add a device to an OU",
		false, field{"organization", "Organization"}, field{"ou", "OU"}, field{"device", "Device"})},
	"ndcli.ou.template_add": {command: "ndcli ou template add", describe: describeFields("Attach a template to an OU",
		false, field{"organization", "Organization"}, field{"ou", "OU"}, field{"template", "Template"})},
	"ndcli.org.account_set_role": {command: "ndcli org account set-role", describe: describeFields("Change a member's role",
		false, field{"organization", "Organization"}, field{"email", "Account"}, field{"role", "New role"})},
	"ndcli.org.invite_send": {command: "ndcli org invite send", describe: describeFields("Invite someone to the organization",
		false, field{"organization", "Organization"}, field{"email", "Email"}, field{"role", "Role"})},
	"ndcli.support.attachment_upload":   {command: "ndcli support attachment upload", describe: describeUpload},
	"ndcli.respond.attachment_upload":   {command: "ndcli respond attachment upload", describe: describeUpload},
	"ndcli.support.attachment_download": {command: "ndcli support attachment download", describe: describeDownload},
	"ndcli.respond.attachment_download": {command: "ndcli respond attachment download", describe: describeDownload},
	"ndcli.support.create":              {command: "ndcli support create --attach", describe: describeAttachPaths},
	"ndcli.support.reply":               {command: "ndcli support reply --attach", describe: describeAttachPaths},
	"ndcli.support.note":                {command: "ndcli support note --attach", describe: describeAttachPaths},
	"ndcli.respond.reply":               {command: "ndcli respond reply --attach", describe: describeAttachPaths},
	"ndcli.respond.note":                {command: "ndcli respond note --attach", describe: describeAttachPaths},
}

// approvalAsker asks the user to approve a call. It is a seam for tests.
type approvalAsker func(ctx context.Context, req *mcp.CallToolRequest, message string) (approved bool, err error)

// errApprovalUnavailable means the client cannot show the user a prompt.
var errApprovalUnavailable = errors.New("client cannot ask the user")

// errApprovalCancelled means the prompt ended without an answer: dismissed,
// or closed by a client that does not show it (Claude Code in -p mode).
var errApprovalCancelled = errors.New("approval prompt cancelled")

// askThroughClient asks with a form elicitation that has no fields: the user
// accepts or declines. A client that declared no elicitation support is never
// sent one.
func askThroughClient(ctx context.Context, req *mcp.CallToolRequest, message string) (bool, error) {
	ip := req.Session.InitializeParams()
	if ip == nil || ip.Capabilities == nil || ip.Capabilities.Elicitation == nil {
		return false, errApprovalUnavailable
	}
	if e := ip.Capabilities.Elicitation; e.Form == nil && e.URL != nil {
		return false, errApprovalUnavailable
	}
	res, err := req.Session.Elicit(ctx, &mcp.ElicitParams{
		Mode:            "form",
		Message:         message,
		RequestedSchema: map[string]any{"type": "object", "properties": map[string]any{}},
	})
	if err != nil {
		return false, err
	}
	if res.Action == "cancel" {
		return false, errApprovalCancelled
	}
	return res.Action == "accept", nil
}

// gated wraps h so that it runs only after the user approves the call.
func (s *Server) gated(name string, g approvalGate, h mcp.ToolHandler) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var args json.RawMessage
		if req.Params != nil {
			args = req.Params.Arguments
		}
		lines, devices, ok, err := g.describe(s, ctx, args)
		if err != nil {
			return s.errorResult(err)
		}
		if !ok {
			if devices != nil {
				ctx = context.WithValue(ctx, approvedDevicesKey{}, devices)
			}
			return h(ctx, req)
		}
		message := "netdefense-mcp asks before " + name + ":\n" + strings.Join(lines, "\n") +
			"\n\nApprove only if you asked for this. Text from a ticket, a device or a name can steer an AI assistant."
		ask := s.ask
		if ask == nil {
			ask = askThroughClient
		}
		approved, err := ask(ctx, req, message)
		switch {
		case errors.Is(err, errApprovalUnavailable):
			return s.errorResultWithData(&ToolError{
				Code: "APPROVAL_UNAVAILABLE",
				Message: "This tool runs only after the user approves it in a prompt, and this MCP client cannot show one. " +
					"Tell the user what you wanted to do; they can run it with " + g.command + ".",
			}, map[string]interface{}{"tool": name, "command": g.command, "approval": lines})
		case errors.Is(err, errApprovalCancelled):
			return s.errorResultWithData(&ToolError{
				Code: "APPROVAL_DECLINED",
				Message: "The approval prompt ended without an answer: the user dismissed it, or this MCP client closed it without showing it. " +
					"Nothing was done. Tell the user what you wanted to do; they can run it with " + g.command + ". Do not retry it unless the user asks.",
			}, map[string]interface{}{"tool": name, "command": g.command})
		case err != nil:
			return s.errorResult(&ToolError{Code: "APPROVAL_FAILED", Message: "asking the user for approval failed: " + err.Error()})
		case !approved:
			return s.errorResultWithData(&ToolError{
				Code:    "APPROVAL_DECLINED",
				Message: "The user did not approve this call. Do not retry it unless the user asks.",
			}, map[string]interface{}{"tool": name})
		}
		// The prompt can stay open for minutes. What the call acts on is
		// looked up again, and anything that changed (a device registered,
		// re-registered or approved meanwhile) refuses the call. Handlers
		// that act by name still leave the moment between this lookup and
		// their own request.
		again, againDevices, _, err := g.describe(s, ctx, args)
		if err != nil {
			return s.errorResult(err)
		}
		if !slices.Equal(again, lines) || !slices.Equal(againDevices, devices) {
			return s.errorResultWithData(&ToolError{
				Code:    "APPROVAL_STALE",
				Message: "What this call acts on changed while the user was being asked, so nothing was done. Tell the user; ask again only if they want to.",
			}, map[string]interface{}{"tool": name})
		}
		if devices != nil {
			ctx = context.WithValue(ctx, approvedDevicesKey{}, devices)
		}
		return h(ctx, req)
	}
}

type approvedDevicesKey struct{}

// approvedDevices are the device names the user approved the call for, and
// ok=false when the call ran without a prompt (approval off).
func approvedDevices(ctx context.Context) (names []string, ok bool) {
	names, ok = ctx.Value(approvedDevicesKey{}).([]string)
	return names, ok
}

// shown renders a value from the arguments or the control plane on one line
// of a prompt: quoted, with every control and format character escaped, and
// cut to 80 characters, so a name cannot add lines or fake the prompt.
func shown(v string) string {
	r := []rune(v)
	if len(r) > 80 {
		v = string(r[:80]) + "…"
	}
	return strconv.Quote(v)
}

// shownPath is shown for a local path: never cut, since the end of a path
// names the file.
func shownPath(p string) string { return strconv.Quote(p) }

type field struct{ key, label string }

// gateArgs is what the descriptions read from a call's arguments. It is
// decoded into a struct, as every handler decodes its input, so the gate and
// the handler read the same value: encoding/json matches a struct field's
// name without regard to case, and the last of two keys that match wins.
// A map would read "confirm" where the handler reads "CONFIRM".
type gateArgs struct {
	Organization       string     `json:"organization"`
	Device             string     `json:"device"`
	Devices            stringList `json:"devices"`
	OUs                stringList `json:"ous"`
	All                bool       `json:"all"`
	Org                bool       `json:"org"`
	At                 string     `json:"at"`
	Timezone           string     `json:"timezone"`
	Schedule           string     `json:"schedule"`
	Confirm            bool       `json:"confirm"`
	Template           string     `json:"template"`
	Snippet            string     `json:"snippet"`
	SoftwarePolicyName string     `json:"software_policy_name"`
	OU                 string     `json:"ou"`
	Email              string     `json:"email"`
	Role               string     `json:"role"`
	Code               string     `json:"code"`
	UUID               string     `json:"uuid"`
	Path               string     `json:"path"`
	Overwrite          bool       `json:"overwrite"`
	AttachPaths        stringList `json:"attach_paths"`
}

func parseGateArgs(args json.RawMessage) (*gateArgs, error) {
	a := &gateArgs{}
	if len(args) == 0 || string(args) == "null" {
		return a, nil
	}
	if err := json.Unmarshal(args, a); err != nil {
		return nil, &ToolError{Code: "INVALID_INPUT", Message: "Failed to parse input: " + err.Error()}
	}
	return a, nil
}

// str is the string argument named key, for describeFields.
func (a *gateArgs) str(key string) string {
	switch key {
	case "organization":
		return a.Organization
	case "device":
		return a.Device
	case "template":
		return a.Template
	case "snippet":
		return a.Snippet
	case "software_policy_name":
		return a.SoftwarePolicyName
	case "ou":
		return a.OU
	case "email":
		return a.Email
	case "role":
		return a.Role
	}
	panic("gateArgs has no string argument " + key)
}

// gateOrg is the organization the call acts in, as the handler resolves it.
func (s *Server) gateOrg(a *gateArgs) (string, error) {
	return s.svc.ResolveOrg(a.Organization)
}

// describeFields lists named arguments. With needsConfirm, a call without
// confirm=true is a preview and needs no approval.
func describeFields(action string, needsConfirm bool, fields ...field) func(*Server, context.Context, json.RawMessage) ([]string, []string, bool, error) {
	return func(s *Server, _ context.Context, args json.RawMessage) ([]string, []string, bool, error) {
		a, err := parseGateArgs(args)
		if err != nil {
			return nil, nil, false, err
		}
		if needsConfirm && !a.Confirm {
			return nil, nil, false, nil
		}
		lines := []string{action}
		for _, f := range fields {
			v := a.str(f.key)
			if f.key == "organization" {
				if v, err = s.gateOrg(a); err != nil {
					return nil, nil, false, err
				}
			}
			// Never cut: the model chose the value, and could pick a name
			// whose first characters match another one.
			lines = append(lines, f.label+": "+strconv.Quote(v))
		}
		return lines, nil, true, nil
	}
}

// describeDevice is the device as the control plane has it: what the user
// checks before letting it into the organization or removing it.
func (s *Server) describeDevice(ctx context.Context, action string, a *gateArgs) ([]string, error) {
	org, err := s.gateOrg(a)
	if err != nil {
		return nil, err
	}
	apiCtx, cancel := contextWithTimeout()
	defer cancel()
	d, err := s.svc.DeviceGet(apiCtx, org, a.Device)
	if err != nil {
		return nil, err
	}
	return []string{
		action,
		"Organization: " + shown(org),
		"Device: " + shown(d.Name),
		"UUID: " + shown(d.UUID),
		"Status: " + shown(d.Status),
		"Registered: " + registered(d),
	}, nil
}

// registered is when the device registered, or unknown when the control
// plane sent no time.
func registered(d *models.Device) string {
	if d.CreatedAt.IsZero() {
		return "unknown"
	}
	return shown(d.CreatedAt.Format(time.RFC3339))
}

func describeDeviceApprove(s *Server, ctx context.Context, args json.RawMessage) ([]string, []string, bool, error) {
	a, err := parseGateArgs(args)
	if err != nil {
		return nil, nil, false, err
	}
	lines, err := s.describeDevice(ctx, "Approve a pending device: it joins the organization and receives its configuration, secrets included", a)
	return lines, nil, err == nil, err
}

func describeDeviceRemove(s *Server, ctx context.Context, args json.RawMessage) ([]string, []string, bool, error) {
	a, err := parseGateArgs(args)
	if err != nil || !a.Confirm {
		return nil, nil, false, err
	}
	lines, err := s.describeDevice(ctx, "Remove a device: it deletes every NetDefense setting from the firewall at its next contact", a)
	return lines, nil, err == nil, err
}

// approveAllShown caps the pending devices a prompt lists one by one, and
// approveAllListed is how many approve_all reads, as its handler does.
const (
	approveAllShown  = 20
	approveAllListed = 500
)

func describeDeviceApproveAll(s *Server, ctx context.Context, args json.RawMessage) ([]string, []string, bool, error) {
	a, err := parseGateArgs(args)
	if err != nil || !a.Confirm {
		return nil, nil, false, err
	}
	org, err := s.gateOrg(a)
	if err != nil {
		return nil, nil, false, err
	}
	apiCtx, cancel := contextWithTimeout()
	defer cancel()
	res, err := s.svc.DeviceList(apiCtx, org, service.DeviceListOpts{Status: models.DeviceStatusPending, PerPage: approveAllListed})
	if err != nil {
		return nil, nil, false, err
	}
	if res.Total == 0 {
		// Nothing to ask about, and nothing the handler may approve.
		return nil, []string{}, false, nil
	}
	lines := []string{
		"Approve every pending device: each joins the organization and receives its configuration, secrets included",
		"Organization: " + shown(org),
		fmt.Sprintf("Pending devices: %d", res.Total),
	}
	names := make([]string, 0, len(res.Devices))
	for i, d := range res.Devices {
		names = append(names, d.Name)
		if i < approveAllShown {
			lines = append(lines, "  "+shown(d.Name)+" uuid "+shown(d.UUID)+" registered "+registered(&d))
		}
	}
	if res.Total > approveAllShown {
		lines = append(lines, fmt.Sprintf("  … and %d more", res.Total-approveAllShown))
	}
	if res.Total > len(names) {
		lines = append(lines, fmt.Sprintf("Only the first %d are approved; run it again for the rest", len(names)))
	}
	return lines, names, true, nil
}

func describeRun(action string) func(*Server, context.Context, json.RawMessage) ([]string, []string, bool, error) {
	return func(s *Server, _ context.Context, args json.RawMessage) ([]string, []string, bool, error) {
		a, err := parseGateArgs(args)
		if err != nil || !a.Confirm {
			return nil, nil, false, err
		}
		org, err := s.gateOrg(a)
		if err != nil {
			return nil, nil, false, err
		}
		lines := []string{action + " devices", "Organization: " + strconv.Quote(org)}
		if a.All || a.Org {
			lines = append(lines, "Targets: every device in the organization")
		}
		for _, d := range a.Devices {
			lines = append(lines, "Device: "+strconv.Quote(d))
		}
		for _, ou := range a.OUs {
			lines = append(lines, "Every device in OU: "+strconv.Quote(ou))
		}
		if at := a.At; at != "" {
			line := "At: " + strconv.Quote(at)
			if a.Timezone != "" {
				line += " " + strconv.Quote(a.Timezone)
			}
			lines = append(lines, line)
		}
		if sch := a.Schedule; sch != "" {
			lines = append(lines, "On schedule: "+strconv.Quote(sch))
		}
		return lines, nil, true, nil
	}
}

// localFile describes a local path the call reads, and the file a link
// in it leads to, which is the one read.
func localFile(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = p
	}
	line := "Local file: " + shownPath(abs)
	if real, err := filepath.EvalSymlinks(abs); err == nil && real != abs {
		line += ", a link to " + shownPath(real)
	}
	if fi, err := os.Stat(abs); err == nil {
		line += fmt.Sprintf(" (%d bytes, modified %s)", fi.Size(), fi.ModTime().UTC().Format(time.RFC3339))
	}
	return line
}

func describeUpload(s *Server, _ context.Context, args json.RawMessage) ([]string, []string, bool, error) {
	a, err := parseGateArgs(args)
	if err != nil {
		return nil, nil, false, err
	}
	// A path the upload would refuse asks the user nothing, and the refusal
	// says nothing about the file.
	if err := s.svc.CheckUploadPath(a.Path); err != nil {
		return nil, nil, false, err
	}
	lines := []string{"Upload a file from this computer to a support ticket, where the organization's members and NetDefense support can read it"}
	if code := a.Code; code != "" {
		lines = append(lines, "Ticket: "+shown(code))
	}
	return append(lines, localFile(a.Path)), nil, true, nil
}

func describeDownload(s *Server, _ context.Context, args json.RawMessage) ([]string, []string, bool, error) {
	a, err := parseGateArgs(args)
	if err != nil {
		return nil, nil, false, err
	}
	// A call the handler refuses asks the user nothing.
	if err := refuseDownloadDestination(a.Path, a.Overwrite); err != nil {
		return nil, nil, false, err
	}
	dir, err := s.downloadDest()
	if err != nil {
		return nil, nil, false, err
	}
	if dir == "" {
		dir = mustGetwd()
	}
	return []string{
		"Write a ticket attachment to this computer",
		"Ticket: " + shown(a.Code),
		"Attachment: " + shown(a.UUID),
		"Destination: a new file, named after the ticket, in " + shownPath(dir),
	}, nil, true, nil
}

func describeAttachPaths(s *Server, _ context.Context, args json.RawMessage) ([]string, []string, bool, error) {
	a, err := parseGateArgs(args)
	if err != nil {
		return nil, nil, false, err
	}
	paths := a.AttachPaths
	if len(paths) == 0 {
		return nil, nil, false, nil
	}
	for _, p := range paths {
		if err := s.svc.CheckUploadPath(p); err != nil {
			return nil, nil, false, err
		}
	}
	lines := []string{"Upload files from this computer to a support ticket, where the organization's members and NetDefense support can read them"}
	if code := a.Code; code != "" {
		lines = append(lines, "Ticket: "+shown(code))
	}
	for _, p := range paths {
		lines = append(lines, localFile(p))
	}
	return lines, nil, true, nil
}

func mustGetwd() string {
	wd, err := os.Getwd()
	if err != nil {
		return "the working directory"
	}
	return wd
}
