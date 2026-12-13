package service

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/netdefense-io/NDCLI/internal/api"
)

func TestDeleteBlockers(t *testing.T) {
	for _, tc := range []struct {
		name      string
		err       error
		wantMsg   string
		wantNames []string
		wantCount int
		wantOK    bool
	}{
		{"listed in full", wrapAPI("%v", &api.APIError{Code: "HAS_DEPENDENCIES", Message: "Cannot delete", BlockingResources: []string{"fw01", "fw02"}, BlockingCount: 2}),
			"Cannot delete", []string{"fw01", "fw02"}, 2, true},
		{"count beyond the list", fmt.Errorf("delete: %w", &api.APIError{Code: "HAS_DEPENDENCIES", BlockingResources: []string{"a"}, BlockingCount: 12}),
			"", []string{"a"}, 12, true},
		{"no count", &api.APIError{Code: "HAS_DEPENDENCIES", BlockingResources: []string{"a", "b"}},
			"", []string{"a", "b"}, 2, true},
		{"another code with a list", &api.APIError{Code: "FIRMWARE_SPEC_MANAGED", BlockingResources: []string{"fast"}, BlockingCount: 1},
			"", nil, 0, false},
		{"nothing named", &api.APIError{Code: "HAS_DEPENDENCIES", BlockingCount: 3}, "", nil, 0, false},
		{"not an API error", errors.New("boom"), "", nil, 0, false},
		{"nil", nil, "", nil, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := DeleteBlockers(tc.err)
			if ok != tc.wantOK || got.Message != tc.wantMsg || got.Count != tc.wantCount || !slices.Equal(got.Names, tc.wantNames) {
				t.Errorf("got (%+v, %v), want (%q, %v, %d, %v)", got, ok, tc.wantMsg, tc.wantNames, tc.wantCount, tc.wantOK)
			}
		})
	}
}
