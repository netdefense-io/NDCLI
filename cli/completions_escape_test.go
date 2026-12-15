package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/spf13/cobra"

	"github.com/netdefense-io/NDCLI/internal/api"
)

// Completion lookups carry the organization and the typed name path-escaped.
func TestCompletionRoutesEscapeTheNames(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.URL.EscapedPath())
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"items":[]}`)
	}))
	defer srv.Close()

	origClient := apiClient
	apiClient = api.NewClient(srv.URL, false, &noopAuthProvider{})
	t.Cleanup(func() { apiClient = origClient })

	cmd := &cobra.Command{Use: "x"}
	cmd.Flags().String("org", "", "")
	_ = cmd.Flags().Set("org", "ac/me")

	completeOUs(cmd, nil, "")
	completeOUThenVariable(cmd, []string{"a/b?c"}, "")

	want := []string{"/api/v1/organizations/ac%2Fme/ous", "/api/v1/organizations/ac%2Fme/ous/a%2Fb%3Fc/variables"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("requests = %q, want %q", got, want)
	}
}
