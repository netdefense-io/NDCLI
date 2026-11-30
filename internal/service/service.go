// Package service provides the shared application layer for ndcli and the
// MCP server. Each domain (device, org, ou, ...) exposes typed methods that
// take resolved arguments and return typed results — no cobra, no stdout, no
// JSON wrapping. Both front-ends are thin wrappers over this package.
package service

import (
	"reflect"

	"github.com/netdefense-io/NDCLI/internal/api"
	"github.com/netdefense-io/NDCLI/internal/auth"
	"github.com/netdefense-io/NDCLI/internal/config"
	"github.com/netdefense-io/NDCLI/internal/models"
)

// authManager is the minimal interface required from the auth package.
// Defined here so unit tests can supply a lightweight stub without pulling in
// the concrete *auth.Manager (which requires storage backends and an OAuth2
// provider). *auth.Manager satisfies this interface; the conversion in New
// guards the nil-pointer-in-interface footgun.
type authManager interface {
	IsAuthenticated() bool
	SessionStatus() *models.SessionStatus
	GetAccessToken() (string, error)
	ForceRefresh() error
	GetUserInfo() (*models.UserInfo, error)
	GetTokenSummary() map[string]interface{}
	GetStorageName() string
	Logout() error
}

// Service is the entry point for all domain operations.
type Service struct {
	api  *api.Client
	auth authManager
	cfg  *config.Config

	// uploadDirs confines attachment uploads when confineUploads is set
	// (ConfineUploadsTo); netdefense-mcp sets it, the CLI does not.
	uploadDirs     []string
	confineUploads bool
}

// New constructs a Service from already-initialised dependencies. Callers own
// the lifetime of the auth manager.
func New(apiClient *api.Client, authMgr *auth.Manager, cfg *config.Config) *Service {
	// Assign via the interface only when non-nil: a nil *auth.Manager stored
	// inside an interface value is not equal to nil, which would break the
	// s.auth == nil guards throughout the package.
	var am authManager
	if authMgr != nil {
		am = authMgr
	}
	return &Service{
		api:  apiClient,
		auth: am,
		cfg:  cfg,
	}
}

// NewFromProvider constructs a Service from an auth implementation other
// than the concrete *auth.Manager — e.g. *auth.StaticTokenProvider, used for
// NDCLI_TOKEN static-PAT auth by the CLI, the TUI and netdefense-mcp. Callers
// with no auth manager at all should use New(client, nil, cfg) instead.
func NewFromProvider(apiClient *api.Client, am authManager, cfg *config.Config) *Service {
	// Same nil-pointer-in-interface guard New() applies: a typed-nil
	// concrete pointer passed as am would otherwise box into a non-nil
	// authManager interface value, silently defeating every s.auth == nil
	// check downstream. Every caller passes a real, non-nil
	// *auth.StaticTokenProvider today, but the guard is one line and keeps
	// this constructor correct for the next one.
	if rv := reflect.ValueOf(am); am != nil && rv.Kind() == reflect.Ptr && rv.IsNil() {
		am = nil
	}
	return &Service{
		api:  apiClient,
		auth: am,
		cfg:  cfg,
	}
}

// API returns the underlying API client. Exposed for callers that still need
// raw access during the migration; new code should prefer typed service
// methods.
func (s *Service) API() *api.Client { return s.api }

// Config returns the loaded configuration.
func (s *Service) Config() *config.Config { return s.cfg }

// RequireAuth verifies that a valid access token is available, refreshing it
// transparently when the stored access token is expired but a refresh token
// is still valid. Returns a typed *Error so callers can map it to their own
// surface (CLI message, MCP error code).
func (s *Service) RequireAuth() error {
	if s.auth == nil {
		return &Error{
			Code:    CodeNotAuthenticated,
			Message: "Not authenticated. Please run 'ndcli auth login' first.",
		}
	}
	// GetAccessToken attempts a refresh when the access token is expired, so
	// an error here means the refresh also failed (or no tokens exist at all).
	if _, err := s.auth.GetAccessToken(); err != nil {
		return &Error{
			Code:    CodeAuthFailed,
			Message: "Authentication failed. Please run 'ndcli auth login' to re-authenticate.",
			Err:     err,
		}
	}
	return nil
}

// ResolveOrg returns the organization to use, falling back to the configured
// default when input is empty.
func (s *Service) ResolveOrg(input string) (string, error) {
	if input != "" {
		return input, nil
	}
	if s.cfg != nil && s.cfg.Organization.Name != "" {
		return s.cfg.Organization.Name, nil
	}
	return "", &Error{
		Code:    CodeOrgRequired,
		Message: "Organization is required: pass organization, or set organization.name in the config.",
	}
}
