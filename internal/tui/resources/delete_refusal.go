package resources

import (
	"fmt"
	"strings"

	"github.com/netdefense-io/NDCLI/internal/service"
)

// deleteRefusal puts what blocks a delete refused with HAS_DEPENDENCIES on the
// one line the status bar shows. The status bar cuts a long line on the right,
// so the count comes first and the server's sentence is left out. The code of
// the wrapped refusal is the one that shows. Any other error is returned as is.
func deleteRefusal(err error, noun string) error {
	blocked, ok := service.DeleteBlockers(err)
	if !ok {
		return err
	}
	text := fmt.Sprintf("delete blocked by %d %s: %s", blocked.Count, noun, strings.Join(blocked.Names, ", "))
	return &service.Error{Code: service.CodeAPIError, Message: text, Err: err}
}
