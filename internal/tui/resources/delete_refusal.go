package resources

import (
	"fmt"
	"strings"

	"github.com/netdefense-io/NDCLI/internal/service"
)

// deleteRefusal puts what blocks a delete refused with HAS_DEPENDENCIES on the
// one line the status bar shows. Any other error is returned as is.
func deleteRefusal(err error, noun string) error {
	return blockedRefusal(err, service.DeleteBlockers, noun, "")
}

// scheduleDeleteRefusal puts the firmware tracks that hold a schedule, and how
// to detach them, on the status bar's one line. Any other error is returned as
// is.
func scheduleDeleteRefusal(err error) error {
	return blockedRefusal(err, service.ScheduleHeldByTracks, "firmware track(s)",
		"; detach each with 'ndcli firmware track schedule <track> --no-schedule'")
}

// blockedRefusal is the one-line form of a delete refusal that read
// recognizes. The status bar cuts a long line on the right, so the count comes
// first and the server's sentence is left out. The code of the wrapped refusal
// is the one that shows.
func blockedRefusal(err error, read func(error) (service.DeleteBlocked, bool), noun, hint string) error {
	blocked, ok := read(err)
	if !ok {
		return err
	}
	text := fmt.Sprintf("delete blocked by %d %s: %s%s", blocked.Count, noun, strings.Join(blocked.Names, ", "), hint)
	return &service.Error{Code: service.CodeAPIError, Message: text, Err: err}
}
