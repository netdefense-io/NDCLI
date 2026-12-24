package mcp

import (
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// toolKind is what a tool does to its environment. It sets the tool's
// annotations and decides whether the tool is registered in read-only mode.
type toolKind int

const (
	// readOnly tools change nothing, on the control plane, on a device or on
	// the machine running this server.
	readOnly toolKind = iota + 1
	// additive tools create, attach, enable or start something and never
	// overwrite or remove what exists.
	additive
	// destructive tools overwrite, detach, disable or remove something, write
	// a local file, or act on a device (reboot, shell, sync, upgrade).
	destructive
)

// annotations are the hints a host reads before a call. Every hint is set
// explicitly: destructiveHint and openWorldHint default to true when absent.
// openWorldHint is false for every tool: each acts only on the caller's own
// NetDefense organizations and devices.
func (k toolKind) annotations() *mcp.ToolAnnotations {
	no := false
	yes := true
	a := &mcp.ToolAnnotations{OpenWorldHint: &no, DestructiveHint: &no}
	switch k {
	case readOnly:
		a.ReadOnlyHint = true
	case destructive:
		a.DestructiveHint = &yes
	}
	return a
}

// addTool registers t with the annotations of its kind in toolKinds. In
// read-only mode only readOnly tools are registered. A tool missing from
// toolKinds panics, so no tool ships unclassified.
func (s *Server) addTool(t *mcp.Tool, h mcp.ToolHandler) {
	kind, ok := toolKinds[t.Name]
	if !ok {
		panic(fmt.Sprintf("tool %q has no entry in toolKinds", t.Name))
	}
	if s.readOnly && kind != readOnly {
		return
	}
	t.Annotations = kind.annotations()
	if g, ok := approvalGates[t.Name]; ok && !s.noApproval {
		t.Description += " " + approvalNote
		h = s.gated(t.Name, g, h)
	}
	s.mcpServer.AddTool(t, h)
}

// toolKinds classifies every tool the server registers.
var toolKinds = map[string]toolKind{
	"ndcli.auth.me":           readOnly,
	"ndcli.auth.refresh":      additive,
	"ndcli.auth.status":       readOnly,
	"ndcli.auth.token_create": additive,
	"ndcli.auth.token_list":   readOnly,
	"ndcli.auth.token_revoke": destructive,

	"ndcli.backup.config_delete":       destructive,
	"ndcli.backup.config_disable":      destructive,
	"ndcli.backup.config_enable":       additive,
	"ndcli.backup.config_set_schedule": destructive,
	"ndcli.backup.config_show":         readOnly,
	"ndcli.backup.config_test":         additive,
	"ndcli.backup.config_update":       destructive,
	"ndcli.backup.disable":             destructive,
	"ndcli.backup.enable":              additive,
	"ndcli.backup.show":                readOnly,
	"ndcli.backup.status":              readOnly,

	"ndcli.config.show": readOnly,

	"ndcli.device.approve":       additive,
	"ndcli.device.approve_all":   additive,
	"ndcli.device.console_close": additive,
	"ndcli.device.console_exec":  destructive,
	"ndcli.device.console_list":  readOnly,
	"ndcli.device.console_open":  additive,
	"ndcli.device.describe":      readOnly,
	"ndcli.device.effective":     readOnly,
	"ndcli.device.health":        readOnly,
	"ndcli.device.list":          readOnly,
	"ndcli.device.rebind_token":  additive,
	"ndcli.device.remove":        destructive,
	"ndcli.device.rename":        destructive,
	"ndcli.device.snippets":      readOnly,

	"ndcli.firmware.config_create":   additive,
	"ndcli.firmware.config_delete":   destructive,
	"ndcli.firmware.config_disable":  destructive,
	"ndcli.firmware.config_enable":   additive,
	"ndcli.firmware.config_show":     readOnly,
	"ndcli.firmware.config_update":   destructive,
	"ndcli.firmware.device_set":      destructive,
	"ndcli.firmware.failure_clear":   destructive,
	"ndcli.firmware.history":         readOnly,
	"ndcli.firmware.rollout":         readOnly,
	"ndcli.firmware.status":          readOnly,
	"ndcli.firmware.track_schedule":  destructive,
	"ndcli.firmware.track_set":       destructive,
	"ndcli.firmware.track_show":      readOnly,
	"ndcli.firmware.version_halt":    destructive,
	"ndcli.firmware.version_halts":   readOnly,
	"ndcli.firmware.version_promote": destructive,
	"ndcli.firmware.version_unhalt":  destructive,

	"ndcli.network.create":          additive,
	"ndcli.network.delete":          destructive,
	"ndcli.network.describe":        readOnly,
	"ndcli.network.link_create":     additive,
	"ndcli.network.link_delete":     destructive,
	"ndcli.network.link_describe":   readOnly,
	"ndcli.network.link_list":       readOnly,
	"ndcli.network.link_update":     destructive,
	"ndcli.network.list":            readOnly,
	"ndcli.network.member_add":      additive,
	"ndcli.network.member_describe": readOnly,
	"ndcli.network.member_list":     readOnly,
	"ndcli.network.member_remove":   destructive,
	"ndcli.network.member_update":   destructive,
	"ndcli.network.prefix_add":      additive,
	"ndcli.network.prefix_list":     readOnly,
	"ndcli.network.prefix_remove":   destructive,
	"ndcli.network.prefix_update":   destructive,
	"ndcli.network.update":          destructive,

	"ndcli.org.account_disable":       destructive,
	"ndcli.org.account_enable":        additive,
	"ndcli.org.account_list":          readOnly,
	"ndcli.org.account_set_role":      destructive,
	"ndcli.org.connect_transport":     readOnly,
	"ndcli.org.create":                additive,
	"ndcli.org.delete":                destructive,
	"ndcli.org.describe":              readOnly,
	"ndcli.org.invite_accept":         additive,
	"ndcli.org.invite_decline":        destructive,
	"ndcli.org.invite_list":           readOnly,
	"ndcli.org.invite_revoke":         destructive,
	"ndcli.org.invite_send":           additive,
	"ndcli.org.list":                  readOnly,
	"ndcli.org.quota":                 readOnly,
	"ndcli.org.set_connect_transport": destructive,
	"ndcli.org.set_default_ou":        destructive,
	"ndcli.org.set_unverified_repos":  destructive,

	"ndcli.ou.add_device":      additive,
	"ndcli.ou.create":          additive,
	"ndcli.ou.delete":          destructive,
	"ndcli.ou.describe":        readOnly,
	"ndcli.ou.effective":       readOnly,
	"ndcli.ou.device_list":     readOnly,
	"ndcli.ou.list":            readOnly,
	"ndcli.ou.remove_device":   destructive,
	"ndcli.ou.rename":          destructive,
	"ndcli.ou.template_add":    additive,
	"ndcli.ou.template_list":   readOnly,
	"ndcli.ou.template_remove": destructive,

	"ndcli.respond.attachment_delete":   destructive,
	"ndcli.respond.attachment_download": destructive,
	"ndcli.respond.attachment_upload":   additive,
	"ndcli.respond.close":               destructive,
	"ndcli.respond.get":                 readOnly,
	"ndcli.respond.list":                readOnly,
	"ndcli.respond.me":                  readOnly,
	"ndcli.respond.messages":            readOnly,
	"ndcli.respond.note":                additive,
	"ndcli.respond.reopen":              destructive,
	"ndcli.respond.reply":               additive,
	"ndcli.respond.update":              destructive,

	"ndcli.run.backup":           additive,
	"ndcli.run.firmware_upgrade": destructive,
	"ndcli.run.ping":             additive,
	"ndcli.run.plugin_install":   destructive,
	"ndcli.run.plugin_reload":    destructive,
	"ndcli.run.poweroff":         destructive,
	"ndcli.run.restart":          destructive,

	"ndcli.schedule.create":        additive,
	"ndcli.schedule.delete":        destructive,
	"ndcli.schedule.describe":      readOnly,
	"ndcli.schedule.disable":       destructive,
	"ndcli.schedule.enable":        additive,
	"ndcli.schedule.list":          readOnly,
	"ndcli.schedule.tasks.disable": destructive,
	"ndcli.schedule.tasks.enable":  additive,
	"ndcli.schedule.tasks.list":    readOnly,
	"ndcli.schedule.tasks.remove":  destructive,

	"ndcli.snippet.create":         additive,
	"ndcli.snippet.delete":         destructive,
	"ndcli.snippet.describe":       readOnly,
	"ndcli.snippet.example":        readOnly,
	"ndcli.snippet.list":           readOnly,
	"ndcli.snippet.pull":           destructive,
	"ndcli.snippet.rename":         destructive,
	"ndcli.snippet.set_priority":   destructive,
	"ndcli.snippet.update_content": destructive,

	"ndcli.software.block_package":     destructive,
	"ndcli.software.create":            additive,
	"ndcli.software.delete":            destructive,
	"ndcli.software.describe":          readOnly,
	"ndcli.software.list":              readOnly,
	"ndcli.software.remove_external":   destructive,
	"ndcli.software.remove_repository": destructive,
	"ndcli.software.rename":            destructive,
	"ndcli.software.require_package":   destructive,
	"ndcli.software.set_external":      destructive,
	"ndcli.software.set_repository":    destructive,
	"ndcli.software.update_content":    destructive,
	"ndcli.software.waive_package":     destructive,

	"ndcli.support.attachment_delete":   destructive,
	"ndcli.support.attachment_download": destructive,
	"ndcli.support.attachment_upload":   additive,
	"ndcli.support.close":               destructive,
	"ndcli.support.create":              additive,
	"ndcli.support.get":                 readOnly,
	"ndcli.support.list":                readOnly,
	"ndcli.support.messages":            readOnly,
	"ndcli.support.note":                additive,
	"ndcli.support.participant_add":     additive,
	"ndcli.support.participant_remove":  destructive,
	"ndcli.support.reopen":              destructive,
	"ndcli.support.reply":               additive,
	"ndcli.support.update":              destructive,

	"ndcli.sync.apply":  destructive,
	"ndcli.sync.status": readOnly,

	"ndcli.task.cancel":   destructive,
	"ndcli.task.describe": readOnly,
	"ndcli.task.list":     readOnly,

	"ndcli.template.add_snippet":     additive,
	"ndcli.template.add_software":    additive,
	"ndcli.template.create":          additive,
	"ndcli.template.delete":          destructive,
	"ndcli.template.describe":        readOnly,
	"ndcli.template.effective":       readOnly,
	"ndcli.template.list":            readOnly,
	"ndcli.template.remove_snippet":  destructive,
	"ndcli.template.remove_software": destructive,
	"ndcli.template.update":          destructive,

	"ndcli.variable.create":   additive,
	"ndcli.variable.delete":   destructive,
	"ndcli.variable.describe": readOnly,
	"ndcli.variable.list":     readOnly,
	"ndcli.variable.overview": readOnly,
	"ndcli.variable.set":      destructive,
}
