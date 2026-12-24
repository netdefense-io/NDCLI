package cli

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/netdefense-io/NDCLI/internal/models"
	"github.com/netdefense-io/NDCLI/internal/output"
	"github.com/netdefense-io/NDCLI/internal/service"
)

const effectiveLong = `Rules come first, as one firewall table in the order the device evaluates
them: Prepend, the device's own local rules, then Append. Every other snippet
type follows, each snippet as label and value rows from its type's summary.
--details (or -f detailed) adds every field of each snippet with its meaning
from the snippet types, and the variable matrix. -f json prints the server's
answer as sent. Secrets are redacted by the server and shown as [REDACTED].`

var deviceEffectiveCmd = &cobra.Command{
	Use:   "effective <name>",
	Short: "Show what a sync of the device would send, and why",
	Long: `Show what a sync of the device would send, item by item: each snippet with its
template and the OUs that bring it, its status (applied, shadowed, conflict,
unresolved, blocked) with the reason and what would lift it, and each
variable's winning value and scope. The build result comes first: when any
issue fails the build, a sync sends nothing. Nothing is sent to the device.

` + effectiveLong,
	Args:              cobra.ExactArgs(1),
	ValidArgsFunction: completeDevices,
	RunE:              runDeviceEffective,
}

var ouEffectiveCmd = &cobra.Command{
	Use:   "effective <name>",
	Short: "Show what an OU contributes, and its member devices' builds",
	Long: `Show what an OU contributes (its templates, their snippets in priority order,
its own variables) and a page of its member devices, grouped by identical
build. A device's build also depends on its other OUs, so the contribution
alone is not what a device receives: --details shows each group's build.

` + effectiveLong,
	Args:              cobra.ExactArgs(1),
	ValidArgsFunction: completeOUs,
	RunE:              runOUEffective,
}

var templateEffectiveCmd = &cobra.Command{
	Use:   "effective <name>",
	Short: "Show a template's snippets and the values their variables take",
	Long: `Show a template's snippets in priority order with, per variable, the value a
device gets when no other definition reaches it, and the definitions that
override it on some device. There is no final value or build check without a
device: ndcli device effective has those.

` + effectiveLong,
	Args:              cobra.ExactArgs(1),
	ValidArgsFunction: completeTemplates,
	RunE:              runTemplateEffective,
}

func init() {
	deviceCmd.AddCommand(deviceEffectiveCmd)
	ouCmd.AddCommand(ouEffectiveCmd)
	templateCmd.AddCommand(templateEffectiveCmd)
	for _, c := range []*cobra.Command{deviceEffectiveCmd, ouEffectiveCmd, templateEffectiveCmd} {
		c.Flags().Bool("details", false, "Add every field with its meaning, and the variable matrix")
	}
	deviceEffectiveCmd.Flags().Bool("include-inactive", false, "Build a device that is not ENABLED too")
	ouEffectiveCmd.Flags().Bool("include-inactive", false, "Build member devices that are not ENABLED too")
	ouEffectiveCmd.Flags().Int("page", 1, "Page of member devices")
	ouEffectiveCmd.Flags().Int("per-page", 10, "Member devices per page (at most 25)")
}

func runDeviceEffective(cmd *cobra.Command, args []string) error {
	requireAuth()
	org := requireOrganization()
	inactive, _ := cmd.Flags().GetBool("include-inactive")
	d, raw, err := svc.DeviceEffective(context.Background(), org, args[0], service.EffectiveOpts{IncludeInactive: inactive})
	if err != nil {
		return err
	}
	return formatEffective(cmd, &models.EffectiveView{Device: d, Raw: raw})
}

func runOUEffective(cmd *cobra.Command, args []string) error {
	requireAuth()
	org := requireOrganization()
	inactive, _ := cmd.Flags().GetBool("include-inactive")
	page, _ := cmd.Flags().GetInt("page")
	perPage, _ := cmd.Flags().GetInt("per-page")
	o, raw, err := svc.OUEffective(context.Background(), org, args[0],
		service.EffectiveOpts{IncludeInactive: inactive, Page: page, PerPage: perPage})
	if err != nil {
		return err
	}
	return formatEffective(cmd, &models.EffectiveView{OU: o, Raw: raw})
}

func runTemplateEffective(cmd *cobra.Command, args []string) error {
	requireAuth()
	org := requireOrganization()
	t, raw, err := svc.TemplateEffective(context.Background(), org, args[0])
	if err != nil {
		return err
	}
	return formatEffective(cmd, &models.EffectiveView{Template: t, Raw: raw})
}

// formatEffective adds the snippet-type catalogue the human formats read
// their summaries and meanings from. A failed read costs the meanings, never
// the view.
func formatEffective(cmd *cobra.Command, view *models.EffectiveView) error {
	view.Details, _ = cmd.Flags().GetBool("details")
	if outputFormat() != string(output.FormatJSON) {
		view.Catalogue, _ = svc.SnippetCatalogue(context.Background())
	}
	return formatter.FormatEffective(view)
}
