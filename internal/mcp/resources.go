package mcp

import (
	"context"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/netdefense-io/NDCLI/internal/config"
	"github.com/netdefense-io/NDCLI/internal/models"
	"github.com/netdefense-io/NDCLI/internal/service"
)

// registerResources registers all MCP resources
func (s *Server) registerResources() {
	// Static resources
	s.mcpServer.AddResource(&mcp.Resource{
		URI:         "ndcli://config",
		Name:        "NDCLI Configuration",
		Description: "Current NDCLI configuration settings",
		MIMEType:    "application/json",
	}, s.handleConfigResource)

	s.mcpServer.AddResource(&mcp.Resource{
		URI:         "ndcli://auth/status",
		Name:        "Authentication Status",
		Description: "Current authentication status and user information",
		MIMEType:    "application/json",
	}, s.handleAuthResource)

	// Dynamic resources using templates
	s.mcpServer.AddResourceTemplate(&mcp.ResourceTemplate{
		URITemplate: "ndcli://org/{name}",
		Name:        "Organization Details",
		Description: "Get details for a specific organization",
		MIMEType:    "text/plain",
	}, s.handleOrgResource)

	s.mcpServer.AddResourceTemplate(&mcp.ResourceTemplate{
		URITemplate: "ndcli://org/{name}/devices",
		Name:        "Organization Devices",
		Description: "List devices in a specific organization. " + deviceOnlineDescription,
		MIMEType:    "text/plain",
	}, s.handleOrgDevicesResource)
}

func (s *Server) handleConfigResource(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
	cfg := config.Get()

	content := map[string]interface{}{
		"controlplane": map[string]interface{}{
			"host":       cfg.Controlplane.Host,
			"ssl_verify": cfg.Controlplane.SSLVerify,
		},
		"organization": map[string]interface{}{
			"name": cfg.Organization.Name,
		},
		"output": map[string]interface{}{
			"format": cfg.Output.Format,
		},
		"version": config.Version,
	}

	jsonContent, err := marshalJSON(content)
	if err != nil {
		return nil, err
	}

	return &mcp.ReadResourceResult{
		Contents: []*mcp.ResourceContents{
			{
				URI:      "ndcli://config",
				MIMEType: "application/json",
				Text:     jsonContent,
			},
		},
	}, nil
}

// handleAuthResource reports auth state via the shared service layer (never
// s.authManager directly) — s.authManager is nil under static-PAT
// (NDCLI_TOKEN) auth, and svc's own auth field is populated in both modes
// (see NewServer / service.NewFromProvider), so going through svc keeps this
// resource nil-safe without special-casing static-PAT here.
func (s *Server) handleAuthResource(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
	authenticated, status := s.authState()

	var userInfo *models.UserInfo
	if authenticated {
		userInfo, _ = s.svc.AuthLocalUser()
	}

	content := map[string]interface{}{
		"authenticated": authenticated,
		"status":        status,
		"storage":       s.svc.AuthStorageName(),
	}

	if userInfo != nil {
		content["user"] = map[string]interface{}{
			"email": userInfo.Email,
			"name":  userInfo.Name,
		}
	}

	jsonContent, err := marshalJSON(content)
	if err != nil {
		return nil, err
	}

	return &mcp.ReadResourceResult{
		Contents: []*mcp.ResourceContents{
			{
				URI:      "ndcli://auth/status",
				MIMEType: "application/json",
				Text:     jsonContent,
			},
		},
	}, nil
}

func (s *Server) handleOrgResource(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
	// Check auth
	if err := s.checkAuth(); err != nil {
		return nil, err
	}

	// Extract org name from URI: ndcli://org/{name}
	orgName := extractOrgFromURI(req.Params.URI)
	if orgName == "" {
		return nil, &ToolError{Code: "INVALID_URI", Message: "Organization name not found in URI"}
	}

	// Make API call
	apiCtx, cancel := contextWithTimeout()
	defer cancel()

	org, err := s.svc.OrgGet(apiCtx, orgName)
	if err != nil {
		return nil, err
	}

	content := map[string]interface{}{
		"name":         org.Name,
		"status":       org.Status,
		"default_ou":   org.DefaultOU,
		"device_count": org.DeviceCount,
		"created_at":   org.CreatedAt,
	}

	jsonContent, err := marshalJSON(content)
	if err != nil {
		return nil, err
	}

	return orgResourceResult(req.Params.URI, jsonContent), nil
}

func (s *Server) handleOrgDevicesResource(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
	// Check auth
	if err := s.checkAuth(); err != nil {
		return nil, err
	}

	// Extract org name from URI: ndcli://org/{name}/devices
	orgName := extractOrgFromURI(req.Params.URI)
	if orgName == "" {
		return nil, &ToolError{Code: "INVALID_URI", Message: "Organization name not found in URI"}
	}

	// Make API call
	apiCtx, cancel := contextWithTimeout()
	defer cancel()

	result, err := s.svc.DeviceList(apiCtx, orgName, service.DeviceListOpts{PerPage: 100})
	if err != nil {
		return nil, err
	}

	deviceList := make([]map[string]interface{}, 0, len(result.Devices))
	for _, d := range result.Devices {
		deviceList = append(deviceList, map[string]interface{}{
			"name":                 d.Name,
			"uuid":                 d.UUID,
			"status":               d.Status,
			"organizational_units": d.OrganizationalUnits,
			"heartbeat":            d.Heartbeat,
			"online":               d.Online,
		})
	}

	content := map[string]interface{}{
		"organization": orgName,
		"devices":      deviceList,
		"total":        result.Total,
	}

	jsonContent, err := marshalJSON(content)
	if err != nil {
		return nil, err
	}

	return orgResourceResult(req.Params.URI, jsonContent), nil
}

// extractOrgFromURI extracts the organization name from a resource URI
// Handles URIs like:
// - ndcli://org/{name}
// - ndcli://org/{name}/devices
func extractOrgFromURI(uri string) string {
	// Remove the prefix
	trimmed := strings.TrimPrefix(uri, "ndcli://org/")
	if trimmed == uri {
		return ""
	}

	// Split by / and take the first part
	parts := strings.SplitN(trimmed, "/", 2)
	if len(parts) > 0 {
		return parts[0]
	}
	return ""
}

// orgResourceResult carries an organization's data the way a tool result
// does: its names were written by members and devices, so the JSON goes
// between delimiter lines, after a line saying what they hold.
func orgResourceResult(uri, jsonContent string) *mcp.ReadResourceResult {
	tag, block := untrustedBlock(jsonContent)
	return &mcp.ReadResourceResult{
		Contents: []*mcp.ResourceContents{
			{
				URI:      uri,
				MIMEType: "text/plain",
				Text:     untrustedNotice("below", tag) + "\n" + block,
			},
		},
	}
}
