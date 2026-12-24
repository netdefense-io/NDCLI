package output

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/netdefense-io/NDCLI/internal/models"
	"github.com/netdefense-io/NDCLI/internal/sanitize"
)

// sortedSnippetNames returns the snippet-name keys of an undefined-variables-by-snippet
// map in deterministic order, for consistent rendering across table/simple/detailed.
func sortedSnippetNames(m map[string][]string) []string {
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// leadingSpaces counts the number of leading ASCII space characters in s.
func leadingSpaces(s string) int {
	n := 0
	for n < len(s) && s[n] == ' ' {
		n++
	}
	return n
}

// wrapMessageLines wraps each \n-separated paragraph in s to fit width,
// preserving any internal whitespace that aligns columns. Lines that
// already fit pass through verbatim. Lines that exceed width are broken
// at the last space at or before the limit; if no such space exists the
// break is hard at the limit. Continuation lines are indented two
// spaces past the original line's leading whitespace so wrapped change
// rows still sit under their name column.
func wrapMessageLines(s string, width int) []string {
	if width < 1 {
		width = 1
	}
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if len(line) <= width {
			out = append(out, line)
			continue
		}
		hanging := strings.Repeat(" ", leadingSpaces(line)+2)
		for len(line) > width {
			// Find last space at or before width to break on.
			cut := strings.LastIndex(line[:width], " ")
			if cut <= leadingSpaces(line) {
				cut = width
			}
			out = append(out, strings.TrimRight(line[:cut], " "))
			line = hanging + strings.TrimLeft(line[cut:], " ")
		}
		out = append(out, line)
	}
	return out
}

// wrapToWidth splits s into lines no longer than width chars, preferring
// space boundaries. Embedded newlines are preserved; tokens longer than
// width are hard-split. Used to display multi-line messages inside fixed-width
// boxes without truncating (see detailed.FormatTask).
func wrapToWidth(s string, width int) []string {
	if width < 1 {
		width = 1
	}
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if len(line) <= width {
			out = append(out, line)
			continue
		}
		cur := ""
		for _, w := range strings.Fields(line) {
			if len(w) > width {
				if cur != "" {
					out = append(out, cur)
					cur = ""
				}
				for len(w) > width {
					out = append(out, w[:width])
					w = w[width:]
				}
				cur = w
				continue
			}
			switch {
			case cur == "":
				cur = w
			case len(cur)+1+len(w) <= width:
				cur = cur + " " + w
			default:
				out = append(out, cur)
				cur = w
			}
		}
		if cur != "" {
			out = append(out, cur)
		}
	}
	return out
}

// Format represents the output format type
type Format string

const (
	FormatSimple   Format = "simple"
	FormatDetailed Format = "detailed"
	FormatTable    Format = "table"
	FormatJSON     Format = "json"
)

// Formatter defines the interface for output formatters
type Formatter interface {
	// Devices
	FormatDevices(devices []models.Device, total int, quota *models.Quota) error
	FormatDevice(device *models.Device) error

	// Tasks
	FormatTasks(list models.TaskList) error
	FormatTask(task *models.Task) error
	FormatRunResult(result *models.RunResult) error

	// Organizations
	FormatOrganizations(orgs []models.Organization, total int) error
	FormatOrganization(org *models.Organization) error
	FormatOrgQuota(quota *models.OrgQuota) error

	// Organizational Units
	FormatOUs(ous []models.OrganizationalUnit, total int) error
	FormatOU(ou *models.OrganizationalUnit) error

	// Templates
	FormatTemplates(templates []models.Template, total int) error
	FormatTemplate(template *models.Template) error

	// Snippets
	FormatSnippets(snippets []models.Snippet, total int) error
	FormatSnippet(snippet *models.Snippet) error
	FormatSnippetPull(pull *models.SnippetPull) error
	FormatSnippetExamples(snippetType, docs string, examples []models.SnippetExample) error
	FormatSnippetExample(snippetType, docs string, example *models.SnippetExample) error

	// Software policies
	FormatSoftwarePolicies(policies []models.SoftwarePolicy, total int) error
	FormatSoftwarePolicy(policy *models.SoftwarePolicy) error

	// Accounts
	FormatAccounts(accounts []models.Account, total int, quota *models.Quota) error

	// Invitations
	FormatInvitations(invitations []models.Invitation) error
	FormatInvites(invites *models.InvitesResponse) error

	// Auth
	FormatAuthMe(authMe *models.AuthMe) error
	FormatAuthMeUpdate(resp *models.AuthMeUpdateResponse) error

	// Sync
	FormatSyncStatus(items []models.SyncStatusItem, total int) error
	FormatSyncApply(result *models.SyncApplyResponse) error

	// Dashboard / device health
	FormatDashboard(result *models.DashboardResponse) error
	FormatDeviceHealth(result *models.DeviceTelemetryResponse) error

	// Effective views (device, OU, template)
	FormatEffective(view *models.EffectiveView) error

	// Variables
	FormatVariables(variables []models.Variable, total int) error
	FormatVariable(variable *models.Variable) error
	FormatVariableOverview(items []models.VariableOverview, total int) error

	// VPN Networks
	FormatVpnNetworks(networks []models.VpnNetwork, total int, quota *models.Quota) error
	FormatVpnNetwork(network *models.VpnNetwork) error

	// VPN Members
	FormatVpnMembers(members []models.VpnMember, total int) error
	FormatVpnMember(member *models.VpnMember) error

	// VPN Links
	FormatVpnLinks(links []models.VpnLink, total int) error
	FormatVpnLink(link *models.VpnLink) error

	// VPN Effective Connections (computed)
	FormatVpnConnections(connections []models.EffectiveConnection, total int) error
	FormatVpnConnection(connection *models.EffectiveConnection) error

	// VPN Prefixes
	FormatVpnPrefixes(prefixes []models.VpnMemberPrefix, total int) error
	FormatVpnPrefix(prefix *models.VpnMemberPrefix) error

	// Backup
	FormatBackupConfig(config *models.BackupConfig) error
	FormatBackupConfigTest(result *models.BackupConfigTestResponse) error
	FormatDeviceBackupStatuses(statuses []models.DeviceBackupStatus, total int, enabledCount int) error
	FormatDeviceBackupStatus(status *models.DeviceBackupStatus) error
	FormatBackupRunResult(result *models.BackupRunResult) error

	// Schedules
	FormatSchedules(schedules []models.Schedule, total int) error
	FormatSchedule(sch *models.Schedule) error
	FormatScheduledTasks(tasks []models.ScheduledTask, total int) error
	FormatScheduledTaskRegisterResult(result *models.ScheduledTaskRegisterResult) error

	// Support tickets
	FormatTicketList(tickets []models.Ticket, total int, showOrg bool) error
	FormatTicketDetail(ticket *models.Ticket, messages []models.TicketInteraction, messagesTotal int) error
	FormatTicketThread(messages []models.TicketInteraction, total int) error
	FormatTicketAttachment(att *models.TicketAttachment) error
	FormatTicketDownload(result *models.TicketDownloadResult) error
	FormatTicketParticipants(participants []models.TicketParticipant) error
	FormatTicketStatusChange(ticket *models.Ticket) error
	FormatTicketMessagePosted(code string, msg *models.TicketInteraction) error
	FormatTicketAttachmentDeleted(uuid string) error
	FormatSupportProfile(profile *models.SupportResponderProfile) error

	// Personal Access Tokens
	FormatPersonalAccessTokens(tokens []models.PersonalAccessToken) error
	FormatTokenCreated(resp models.TokenCreateResponse) error
	FormatTokenRevoked(name string) error
	FormatActionResult(r *models.ActionResult) error
	FormatApproveAll(r *models.ApproveAllResult) error
	FormatPackageEdit(r *models.PackageEditResult) error
	FormatEntryEdit(r *models.EntryEditResult) error
	FormatAuthShow(a *models.AuthShow) error
	FormatOrgConnectTransport(t *models.OrgConnectTransport) error
	FormatConfigView(c *models.ConfigView) error
	FormatVersion(v *models.VersionInfo) error

	// Task cancel
	FormatTaskCancelled(r *models.TaskCancelResult) error

	// VPN prefix provisioning (network prefix add --value)
	FormatVpnPrefixProvisioned(p VpnPrefixProvision) error
	// network prefix add without --value
	FormatVpnPrefixAdded(p *models.VpnMemberPrefix) error

	// Firmware tracks (staged OPNsense updates)
	FormatFirmwareConfig(config *models.FirmwareConfig) error
	FormatFirmwareConfigDeleted(result *models.FirmwareConfigDeleted) error
	FormatFirmwareTracks(tracks []models.FirmwareTrack) error
	FormatFirmwareTrack(track *models.FirmwareTrack) error
	FormatFirmwareAssignment(result *models.FirmwareAssignment) error
	FormatFirmwareDevices(list *models.FirmwareDeviceList) error
	FormatFirmwareHistory(history *models.FirmwareHistory) error
	FormatFirmwareRollout(rollout *models.FirmwareRollout) error
	FormatFirmwareHalts(list *models.FirmwareHaltList) error
	FormatFirmwareHalt(result *models.FirmwareHaltResult) error
	FormatFirmwarePromotion(result *models.FirmwarePromotion) error
	FormatFirmwareFailuresCleared(result *models.FirmwareFailuresCleared) error

	// Messages
	Success(message string)
	Error(message string)
	Warning(message string)
	Info(message string)
}

// BaseFormatter provides common functionality for all formatters
type BaseFormatter struct {
	Writer io.Writer
}

// NewBaseFormatter creates a new base formatter
func NewBaseFormatter() BaseFormatter {
	return BaseFormatter{Writer: os.Stdout}
}

// Success prints a success message
func (f *BaseFormatter) Success(message string) {
	ColorSuccess.Fprint(f.Writer, "✓ ")
	fmt.Fprintln(f.Writer, message)
}

// Error prints an error message
func (f *BaseFormatter) Error(message string) {
	ColorError.Fprint(f.Writer, "✗ ")
	fmt.Fprintln(f.Writer, message)
}

// Warning prints a warning message
func (f *BaseFormatter) Warning(message string) {
	ColorWarning.Fprint(f.Writer, "⚠ ")
	fmt.Fprintln(f.Writer, message)
}

// Info prints an info message
func (f *BaseFormatter) Info(message string) {
	ColorInfo.Fprint(f.Writer, "ℹ ")
	fmt.Fprintln(f.Writer, message)
}

// GetFormatter returns the appropriate formatter for the given format
func GetFormatter(format string) Formatter {
	selectedFormat = Format(format)
	switch Format(format) {
	case FormatSimple:
		return NewSimpleFormatter()
	case FormatDetailed:
		return NewDetailedFormatter()
	case FormatTable:
		return NewTableFormatter()
	case FormatJSON:
		return NewJSONFormatter()
	default:
		return NewTableFormatter()
	}
}

// runResultHeader builds the one-line summary used by every text formatter
// for `ndcli run` output. JSON serializes the model directly. Plural is
// real (not the parenthesized "task(s)"), and the scheduled-fire timestamp
// is rendered in the user's display tz.
func runResultHeader(result *models.RunResult) string {
	noun := "task"
	if result.Total != 1 {
		noun = "tasks"
	}
	what := fmt.Sprintf("%d %s %s in org %q", result.Total, result.Type, noun, result.Organization)
	if code := runCode(result); code != "" {
		what += fmt.Sprintf(" (run %s)", code)
	}
	if result.ScheduledAt != "" {
		return fmt.Sprintf("Scheduled %s — fires at %s", what, FormatTimestamp(parseRunTime(result.ScheduledAt)))
	}
	return "Created " + what
}

// runCode is the code of the run a result reports, or "" when the control
// plane sent none or sent something that is not a run code.
func runCode(result *models.RunResult) string {
	if models.RunIDPattern.MatchString(result.RunID) {
		return result.RunID
	}
	return ""
}

// runResultFollowUp is the command that lists a run's tasks, or "" when the
// result carries no run code. The organization in it is the one the server
// echoed, so it goes in only when it has an organization name's shape: the
// line is one the user may paste.
func runResultFollowUp(result *models.RunResult) string {
	code := runCode(result)
	if code == "" || !models.OrganizationNamePattern.MatchString(result.Organization) {
		return ""
	}
	return fmt.Sprintf("List the run's tasks with: ndcli task list --run %s -o %s", code, result.Organization)
}

// parseRunTime parses an RFC3339 timestamp into time.Time. Returns the
// zero value (which FormatTimestamp renders as "-") on parse failure or
// empty input — never panics, since render-path failures shouldn't break
// a successful task creation.
func parseRunTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t
	}
	return time.Time{}
}

// parseFirmwareUpgradeData attempts to unmarshal a task Message into a
// models.FirmwareUpgradeData. Returns nil when the message is absent,
// empty, or not a firmware upgrade data block.
func parseFirmwareUpgradeData(raw string) *firmwareUpgradeData {
	raw = strings.TrimSpace(raw)
	if raw == "" || !strings.HasPrefix(raw, "{") {
		return nil
	}
	var d firmwareUpgradeData
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		return nil
	}
	// The outer decode saw the message as one escaped string; this decode is
	// the one that turns a \u001b in it into a live byte.
	sanitize.Struct(reflect.ValueOf(&d))
	// Require at least one firmware-specific field to be present so we
	// don't accidentally claim a generic JSON message as firmware data.
	if d.ResolvedMode == "" && d.FromVersion == "" && d.ToVersion == "" {
		return nil
	}
	return &d
}

// firmwareUpgradeData mirrors models.FirmwareUpgradeData but lives in the
// output package so no import cycle is introduced. Fields must match the
// wire contract exactly.
type firmwareUpgradeData struct {
	ResolvedMode    string `json:"resolved_mode,omitempty"`
	FromVersion     string `json:"from_version,omitempty"`
	ToVersion       string `json:"to_version,omitempty"`
	RebootPerformed bool   `json:"reboot_performed"`
	Applied         bool   `json:"applied"`
	NoUpdate        bool   `json:"no_update"`
	PackagesApplied int    `json:"packages_applied"`
	MixedState      bool   `json:"mixed_state"`
	DryRun          bool   `json:"dry_run"`
	NeedsReboot     bool   `json:"needs_reboot"`
}

// formatFirmwareDataLines returns the firmware upgrade result data block as a
// slice of "Label: value" lines suitable for embedding in any formatter.
// Returns nil when d is nil (nothing to render).
//
// Rendering rules:
//   - dry-run (d.DryRun || !d.Applied && !d.NoUpdate): show "Packages: N to apply"
//     and a "Preview: yes" line — never say "applied" for something that was not.
//   - no-reboot / split-apply (d.Applied && d.MixedState): "Packages: N applied"
//     followed by a "Pending: base/kernel deferred — reboot required" note.
//   - full apply (d.Applied && !d.MixedState): "Packages: N applied".
//   - no-op (d.NoUpdate): single "Result: no update available" line.
func formatFirmwareDataLines(d *firmwareUpgradeData) []string {
	if d == nil {
		return nil
	}
	var lines []string
	if d.NoUpdate {
		lines = append(lines, "Result:   no update available (no-op)")
		return lines
	}

	// Determine whether this was a dry-run / preview. The DryRun flag is the
	// canonical signal; falling back to Applied=false covers older agents that
	// don't emit it yet (excluding no-update, handled above).
	isDryRun := d.DryRun || (!d.Applied && !d.NoUpdate)

	if isDryRun {
		lines = append(lines, "Preview:  yes (dry-run — nothing was installed)")
	}
	if d.ResolvedMode != "" {
		lines = append(lines, fmt.Sprintf("Mode:     %s", d.ResolvedMode))
	}
	if d.FromVersion != "" || d.ToVersion != "" {
		from := d.FromVersion
		if from == "" {
			from = "?"
		}
		to := d.ToVersion
		if to == "" {
			to = "?"
		}
		lines = append(lines, fmt.Sprintf("Version:  %s → %s", from, to))
	}
	if d.PackagesApplied > 0 {
		if isDryRun {
			lines = append(lines, fmt.Sprintf("Packages: %d to apply", d.PackagesApplied))
		} else {
			lines = append(lines, fmt.Sprintf("Packages: %d applied", d.PackagesApplied))
		}
	}
	if d.MixedState {
		lines = append(lines, "Pending:  base/kernel deferred — reboot required to complete upgrade")
	}
	if !isDryRun {
		rebootStr := "no"
		if d.RebootPerformed {
			rebootStr = "yes"
		}
		lines = append(lines, fmt.Sprintf("Rebooted: %s", rebootStr))
		appliedStr := "no"
		if d.Applied {
			appliedStr = "yes"
		}
		lines = append(lines, fmt.Sprintf("Applied:  %s", appliedStr))
	}
	return lines
}

// selectedFormat records the format GetFormatter last handed out, so the
// few helpers that print outside a Formatter can tell whether stdout is
// carrying machine-readable output.
var selectedFormat Format

// PrintPagination prints pagination info. It is a no-op under `-f json`:
// every list command calls it after the formatter, and a trailing human
// page line appended to a JSON document makes the whole thing unparseable.
func PrintPagination(current, total, perPage int) {
	if line := paginationLine(current, total, perPage); line != "" {
		ColorDim.Print(line)
	}
}

// paginationLine returns the line PrintPagination would print, or "" when
// there is nothing to say — one page of results, or JSON output, where a
// human line after the closing brace would break the document.
func paginationLine(current, total, perPage int) string {
	if selectedFormat == FormatJSON || perPage <= 0 || total <= perPage {
		return ""
	}
	totalPages := (total + perPage - 1) / perPage
	return fmt.Sprintf("\nPage %d of %d (showing %d of %d items)\n", current, totalPages, perPage, total)
}
