package models

// The effective views of NDManager (1.125.0 and later):
// GET .../devices/{name}/effective, .../ous/{name}/effective and
// .../templates/{name}/effective. The server runs the SYNC build itself and
// redacts secrets; the client only shows what it sends.

// EffectiveDefinition is one definition of a variable at one scope.
type EffectiveDefinition struct {
	Scope     string  `json:"scope"`
	ScopeName *string `json:"scope_name"`
	Value     *string `json:"value"`
}

// EffectiveVariable is a placeholder of one item, or (with UsedBy) a variable
// of the whole build. Status is resolved, undefined or conflict, and varies
// on the build's summary when items resolve it differently.
type EffectiveVariable struct {
	Name      string                `json:"name"`
	Status    string                `json:"status"`
	Value     *string               `json:"value"`
	Scope     *string               `json:"scope"`
	ScopeName *string               `json:"scope_name"`
	Redacted  bool                  `json:"redacted"`
	Shadowed  []EffectiveDefinition `json:"shadowed"`
	UsedBy    []string              `json:"used_by,omitempty"`
}

// EffectiveReason is why an item is not applied: the code a SYNC returns.
type EffectiveReason struct {
	Code    string  `json:"code"`
	Unblock *string `json:"unblock"`
}

// EffectiveTemplateRef is a template that brings an item, with the OUs that
// bring the template.
type EffectiveTemplateRef struct {
	Name   string   `json:"name"`
	ViaOUs []string `json:"via_ous"`
}

// EffectiveItem is one snippet a device receives, in the order it applies
// them. Status is applied, shadowed, conflict, unresolved or blocked.
type EffectiveItem struct {
	Snippet         string                 `json:"snippet"`
	Type            string                 `json:"type"`
	Priority        int                    `json:"priority"`
	Position        *string                `json:"position"`
	Source          string                 `json:"source"`
	Templates       []EffectiveTemplateRef `json:"templates"`
	Status          string                 `json:"status"`
	Reasons         []EffectiveReason      `json:"reasons"`
	ShadowedBy      []string               `json:"shadowed_by"`
	Variables       []EffectiveVariable    `json:"variables"`
	Content         string                 `json:"content"`
	ContentResolved *string                `json:"content_resolved"`
}

// EffectiveIssue is a build error, or a warning that does not fail the build.
type EffectiveIssue struct {
	Code      string   `json:"code"`
	Message   string   `json:"message"`
	Snippets  []string `json:"snippets"`
	Variables []string `json:"variables"`
}

// EffectiveSoftware is the software policy a device receives.
type EffectiveSoftware struct {
	Present      []string `json:"present"`
	Absent       []string `json:"absent"`
	Repositories []string `json:"repositories"`
	External     []string `json:"external"`
}

// EffectiveBuild is what a SYNC of one device would send. Builds is false
// whenever Issues is not empty: a SYNC then sends nothing.
type EffectiveBuild struct {
	Builds      bool                `json:"builds"`
	SyncCode    *string             `json:"sync_code"`
	Items       []EffectiveItem     `json:"items"`
	Variables   []EffectiveVariable `json:"variables"`
	Issues      []EffectiveIssue    `json:"issues"`
	Warnings    []EffectiveIssue    `json:"warnings"`
	Software    *EffectiveSoftware  `json:"software"`
	VpnNetworks []string            `json:"vpn_networks"`
}

// EffectiveDeviceRef names a device.
type EffectiveDeviceRef struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

// DeviceEffective is the body of GET .../devices/{name}/effective.
type DeviceEffective struct {
	EffectiveBuild
	Device EffectiveDeviceRef `json:"device"`
}

// EffectiveDeviceGroup is member devices whose builds read exactly the same.
type EffectiveDeviceGroup struct {
	EffectiveBuild
	Devices []EffectiveDeviceRef `json:"devices"`
}

// EffectiveDevicePage is one page of an OU's member devices.
type EffectiveDevicePage struct {
	Total   int                    `json:"total"`
	Page    int                    `json:"page"`
	PerPage int                    `json:"per_page"`
	Pages   int                    `json:"pages"`
	Groups  []EffectiveDeviceGroup `json:"groups"`
}

// EffectiveTemplatePosition is a template and its position.
type EffectiveTemplatePosition struct {
	Name     string `json:"name"`
	Position string `json:"position"`
}

// OUEffectiveItem is a snippet the OU contributes.
type OUEffectiveItem struct {
	Snippet      string   `json:"snippet"`
	Type         string   `json:"type"`
	Priority     int      `json:"priority"`
	Position     string   `json:"position"`
	Templates    []string `json:"templates"`
	Placeholders []string `json:"placeholders"`
	Content      string   `json:"content"`
}

// OUEffectiveVariable is an OU-scope variable.
type OUEffectiveVariable struct {
	Name     string  `json:"name"`
	Value    *string `json:"value"`
	Redacted bool    `json:"redacted"`
}

// OUEffective is the body of GET .../ous/{name}/effective.
type OUEffective struct {
	OU struct {
		Name string `json:"name"`
	} `json:"ou"`
	Templates []EffectiveTemplatePosition `json:"templates"`
	Items     []OUEffectiveItem           `json:"items"`
	Variables []OUEffectiveVariable       `json:"variables"`
	Devices   EffectiveDevicePage         `json:"devices"`
}

// TemplateEffectiveVariable is a placeholder of a template's snippet: the
// value a device gets when no other definition reaches it, and the
// definitions that win on some device.
type TemplateEffectiveVariable struct {
	Name      string                `json:"name"`
	Redacted  bool                  `json:"redacted"`
	Value     *string               `json:"value"`
	Scope     *string               `json:"scope"`
	ScopeName *string               `json:"scope_name"`
	Overrides []EffectiveDefinition `json:"overrides"`
}

// TemplateEffectiveItem is one of a template's snippets.
type TemplateEffectiveItem struct {
	Snippet   string                      `json:"snippet"`
	Type      string                      `json:"type"`
	Priority  int                         `json:"priority"`
	Position  string                      `json:"position"`
	Variables []TemplateEffectiveVariable `json:"variables"`
	Content   string                      `json:"content"`
}

// TemplateEffective is the body of GET .../templates/{name}/effective.
type TemplateEffective struct {
	Template    EffectiveTemplatePosition `json:"template"`
	OUs         []string                  `json:"ous"`
	DeviceCount int                       `json:"device_count"`
	Items       []TemplateEffectiveItem   `json:"items"`
}

// EffectiveView is one effective read for the formatters: exactly one of
// Device, OU and Template is set. Raw is the body as the server sent it
// (scrubbed of control characters), which -f json prints. Catalogue gives
// the human formats each type's summary and field meanings; it may be empty
// when the snippet-types read failed. Details adds the full field list and
// the variable matrix.
type EffectiveView struct {
	Device    *DeviceEffective
	OU        *OUEffective
	Template  *TemplateEffective
	Raw       DisplayJSON
	Catalogue []SnippetTypeInfo
	Details   bool
}
