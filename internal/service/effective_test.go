package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func effectiveServer(t *testing.T, status int, body string, seen func(*http.Request)) *Service {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen(r)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return newTestService(t, srv)
}

func TestDeviceEffectiveKeepsTheBodyAsSent(t *testing.T) {
	body := `{"device":{"name":"fw 1","status":"ENABLED"},"builds":true,"items":[{"snippet":"s\u001b[2J","type":"RULE",` +
		`"priority":5,"content":"{}"}],"zeta":1}`
	var path, query string
	svc := effectiveServer(t, 200, body, func(r *http.Request) { path, query = r.URL.EscapedPath(), r.URL.RawQuery })
	d, raw, err := svc.DeviceEffective(context.Background(), "acme", "fw 1", EffectiveOpts{IncludeInactive: true})
	if err != nil {
		t.Fatal(err)
	}
	if path != "/api/v1/organizations/acme/devices/fw%201/effective" || query != "include_inactive=true" {
		t.Errorf("request %s?%s", path, query)
	}
	if d.Device.Name != "fw 1" || len(d.Items) != 1 || d.Items[0].Priority != 5 || d.Items[0].Snippet != "s[2J" {
		t.Errorf("decoded %+v", d)
	}
	// Key order and unknown keys survive; escaped controls do not.
	if !strings.HasSuffix(string(raw), `"zeta":1}`) || strings.Contains(string(raw), `u001b`) {
		t.Errorf("raw = %s", raw)
	}
}

func TestOUEffectivePagesTheDevices(t *testing.T) {
	var query string
	svc := effectiveServer(t, 200, `{"ou":{"name":"edge"},"devices":{"total":0,"groups":[]}}`, func(r *http.Request) { query = r.URL.RawQuery })
	if _, _, err := svc.OUEffective(context.Background(), "acme", "edge", EffectiveOpts{Page: 2, PerPage: 25}); err != nil {
		t.Fatal(err)
	}
	if query != "page=2&per_page=25" {
		t.Errorf("query %q", query)
	}
	_, _, err := svc.OUEffective(context.Background(), "acme", "edge", EffectiveOpts{PerPage: 26})
	var se *Error
	if !errors.As(err, &se) || se.Code != CodeInvalidInput {
		t.Errorf("per_page 26: %v", err)
	}
}

func TestEffectiveNotFound(t *testing.T) {
	_, _, err := effectiveServer(t, 404, `{"detail":"Not Found"}`, func(*http.Request) {}).
		TemplateEffective(context.Background(), "acme", "t")
	var se *Error
	if !errors.As(err, &se) || se.Code != CodeServerTooOld {
		t.Errorf("bare 404: %v", err)
	}
	_, _, err = effectiveServer(t, 404, `{"code":"TEMPLATE_NOT_FOUND","error":"Template 't' not found"}`, func(*http.Request) {}).
		TemplateEffective(context.Background(), "acme", "t")
	if !errors.As(err, &se) || se.Code == CodeServerTooOld {
		t.Errorf("coded 404 must pass through: %v", err)
	}
}

func TestEffectiveRefusesAnEmptyName(t *testing.T) {
	svc := effectiveServer(t, 404, `{"detail":"Not Found"}`, func(*http.Request) { t.Error("request sent") })
	_, _, err := svc.DeviceEffective(context.Background(), "acme", "", EffectiveOpts{})
	var se *Error
	if !errors.As(err, &se) || se.Code != CodeInvalidInput {
		t.Errorf("empty name: %v", err)
	}
}
