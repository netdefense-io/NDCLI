package service

import (
	"bytes"
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/netdefense-io/NDCLI/internal/api"
	"github.com/netdefense-io/NDCLI/internal/models"
)

// EffectiveOpts are the inputs of the device and OU effective reads.
type EffectiveOpts struct {
	// IncludeInactive builds a device (or OU members) that is not ENABLED too.
	IncludeInactive bool
	// Page and PerPage page an OU's member devices (zero: the server's default).
	Page, PerPage int
}

// DeviceEffective returns what a SYNC of the device would send, item by item,
// and why. raw is the body as sent, scrubbed of control characters.
func (s *Service) DeviceEffective(ctx context.Context, org, device string, opts EffectiveOpts) (*models.DeviceEffective, models.DisplayJSON, error) {
	var out models.DeviceEffective
	raw, err := s.getEffective(ctx, OrgPath(org, "devices", device, "effective"), opts, &out)
	if err != nil {
		return nil, nil, err
	}
	return &out, raw, nil
}

// OUEffective returns what an OU contributes and a page of its member devices,
// grouped by identical build.
func (s *Service) OUEffective(ctx context.Context, org, ou string, opts EffectiveOpts) (*models.OUEffective, models.DisplayJSON, error) {
	var out models.OUEffective
	raw, err := s.getEffective(ctx, OrgPath(org, "ous", ou, "effective"), opts, &out)
	if err != nil {
		return nil, nil, err
	}
	return &out, raw, nil
}

// TemplateEffective returns a template's snippets with, per placeholder, the
// value a device gets by default and the definitions that override it.
func (s *Service) TemplateEffective(ctx context.Context, org, template string) (*models.TemplateEffective, models.DisplayJSON, error) {
	var out models.TemplateEffective
	raw, err := s.getEffective(ctx, OrgPath(org, "templates", template, "effective"), EffectiveOpts{}, &out)
	if err != nil {
		return nil, nil, err
	}
	return &out, raw, nil
}

func (s *Service) getEffective(ctx context.Context, path string, opts EffectiveOpts, target interface{}) (models.DisplayJSON, error) {
	// An empty name leaves an empty segment, which the server answers with a
	// bare 404 that would read as a server too old for the route.
	if strings.Contains(path, "//") {
		return nil, &Error{Code: CodeInvalidInput, Message: "a name is required"}
	}
	if opts.Page < 0 || opts.PerPage < 0 || opts.PerPage > 25 {
		return nil, &Error{Code: CodeInvalidInput, Message: "page and per_page must not be negative, and per_page is at most 25"}
	}
	params := map[string]string{}
	if opts.IncludeInactive {
		params["include_inactive"] = "true"
	}
	if opts.Page > 0 {
		params["page"] = strconv.Itoa(opts.Page)
	}
	if opts.PerPage > 0 {
		params["per_page"] = strconv.Itoa(opts.PerPage)
	}
	resp, err := s.api.Get(ctx, path, params)
	if err != nil {
		return nil, wrapAPI("%v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 400 {
		err := api.ParseError(resp)
		// A control plane that predates the route answers a bare 404 with no
		// code; an unknown device, OU or template carries one.
		if api.IsNotFoundError(err) && api.GetErrorCode(err) == "" {
			return nil, &Error{Code: CodeServerTooOld, Message: "this server has no effective view", Err: err}
		}
		return nil, wrapAPI("%v", err)
	}
	body, err := api.ReadBody(resp.Body)
	if err != nil {
		return nil, wrapAPI("%v", err)
	}
	var raw models.DisplayJSON
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, wrapAPI("invalid effective view: %v", err)
	}
	if err := api.DecodeJSON(bytes.NewReader(body), target); err != nil {
		return nil, wrapAPI("invalid effective view: %v", err)
	}
	return raw, nil
}

// SnippetCatalogue reads the snippet-type registry: each type's summary and
// field catalogue.
func (s *Service) SnippetCatalogue(ctx context.Context) ([]models.SnippetTypeInfo, error) {
	resp, err := s.api.Get(ctx, "/api/v1/snippet-types", nil)
	if err != nil {
		return nil, wrapAPI("%v", err)
	}
	var reg models.SnippetTypesResponse
	if err := api.ParseResponse(resp, &reg); err != nil {
		return nil, wrapAPI("%v", err)
	}
	return reg.Types, nil
}
