package service

import (
	"net/url"
	"strings"
)

// OrgPath builds /api/v1/organizations/{org}/{segments...}, each piece
// path-escaped: organization and object names are user input. A query string
// goes after it, never in a segment.
func OrgPath(org string, segments ...string) string {
	var b strings.Builder
	b.WriteString("/api/v1/organizations/")
	b.WriteString(url.PathEscape(org))
	for _, seg := range segments {
		b.WriteString("/")
		b.WriteString(url.PathEscape(seg))
	}
	return b.String()
}

// DevicePath is /api/v1/organizations/{org}/devices/{device}/{leaf}, with the
// organization and device names path-escaped: both are user input.
func DevicePath(org, device, leaf string) string {
	return OrgPath(org, "devices", device, leaf)
}

// firmwarePath builds /api/v1/organizations/{org}/firmware/{segments...}, each
// piece path-escaped: a device name or a release is user input.
func firmwarePath(org string, segments ...string) string {
	return OrgPath(org, append([]string{"firmware"}, segments...)...)
}
