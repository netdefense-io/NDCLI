package resources

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/netdefense-io/NDCLI/internal/api"
	"github.com/netdefense-io/NDCLI/internal/auth"
	"github.com/netdefense-io/NDCLI/internal/service"
	"github.com/netdefense-io/NDCLI/internal/tui/registry"
)

// refusingService answers every request with status and body.
func refusingService(t *testing.T, status int, body string) *service.Service {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return service.New(api.NewClient(srv.URL, false, auth.NewStaticTokenProvider("ndpat_test")), nil, nil)
}

// An OU or organization delete refused with HAS_DEPENDENCIES names what blocks
// it on the status bar's one line, count first, and keeps the server's code.
func TestDeleteRefusalNamesTheBlockers(t *testing.T) {
	for _, tc := range []struct {
		name string
		res  registry.Resource
		body string
		want string
	}{
		{"ou", ouResource{},
			`{"error":"Cannot delete OU with active devices. Remove these devices from OU before deletion:",` +
				`"code":"HAS_DEPENDENCIES","blocking_resources":["fw01","fw02"],"count":2}`,
			"delete blocked by 2 active device(s): fw01, fw02"},
		{"org", orgResource{},
			`{"error":"Cannot delete organization with active OUs. Please delete these OUs first:",` +
				`"code":"HAS_DEPENDENCIES","blocking_resources":["branch","hq"],"count":2}`,
			"delete blocked by 2 active OU(s): branch, hq"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := refusingService(t, http.StatusConflict, tc.body)
			_, err := tc.res.Execute(context.Background(), svc, "acme", "target", "x", nil)
			if err == nil {
				t.Fatal("want the refusal as an error")
			}
			if err.Error() != tc.want {
				t.Errorf("error = %q, want %q", err.Error(), tc.want)
			}
			if got := api.GetErrorCode(err); got != "HAS_DEPENDENCIES" {
				t.Errorf("code = %q, want HAS_DEPENDENCIES kept", got)
			}
		})
	}
}

// A refusal with another code keeps the server's message, even when it lists
// resources.
func TestDeleteRefusalOfAnotherCodeIsUnchanged(t *testing.T) {
	svc := refusingService(t, http.StatusConflict,
		`{"error":"Something else","code":"FIRMWARE_SPEC_MANAGED","blocking_resources":["fast"],"count":1}`)
	_, err := (ouResource{}).Execute(context.Background(), svc, "acme", "branch", "x", nil)
	if err == nil || err.Error() != "Something else" {
		t.Errorf("err = %v, want the server's message", err)
	}
}

// A schedule delete refused because firmware tracks run on the schedule names
// the tracks and the detach command on the status bar's one line, and keeps
// the server's code.
func TestScheduleDeleteRefusalNamesTheTracks(t *testing.T) {
	svc := refusingService(t, http.StatusConflict,
		`{"error":"This schedule carries the update windows of firmware tracks fast, regular. Deleting it would leave their devices pinned.",`+
			`"code":"FIRMWARE_SPEC_MANAGED","blocking_resources":["fast","regular"],"count":2}`)
	_, err := (scheduleResource{}).Execute(context.Background(), svc, "acme", "weekly", "x", nil)
	want := "delete blocked by 2 firmware track(s): fast, regular; detach each with 'ndcli firmware track schedule <track> --no-schedule'"
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
	if got := api.GetErrorCode(err); got != "FIRMWARE_SPEC_MANAGED" {
		t.Errorf("code = %q, want FIRMWARE_SPEC_MANAGED kept", got)
	}
}

// A schedule delete refused for another reason keeps the server's message.
func TestScheduleDeleteOtherRefusalIsUnchanged(t *testing.T) {
	svc := refusingService(t, http.StatusConflict,
		`{"error":"Something else","code":"HAS_DEPENDENCIES","blocking_resources":["fast"],"count":1}`)
	_, err := (scheduleResource{}).Execute(context.Background(), svc, "acme", "weekly", "x", nil)
	if err == nil || err.Error() != "Something else" {
		t.Errorf("err = %v, want the server's message", err)
	}
}
