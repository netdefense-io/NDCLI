package service

import (
	"errors"

	"github.com/netdefense-io/NDCLI/internal/api"
)

// DeleteBlocked is a delete NDManager refused with 409 HAS_DEPENDENCIES.
type DeleteBlocked struct {
	Message string   // the server's sentence
	Names   []string // what blocks the delete, as listed
	Count   int      // how many block it in all; can exceed len(Names)
}

// DeleteBlockers reads err as a HAS_DEPENDENCIES refusal. ok is false for any
// other error, and for a refusal that names nothing.
func DeleteBlockers(err error) (blocked DeleteBlocked, ok bool) {
	var apiErr *api.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != "HAS_DEPENDENCIES" || len(apiErr.BlockingResources) == 0 {
		return DeleteBlocked{}, false
	}
	return DeleteBlocked{
		Message: apiErr.Message,
		Names:   apiErr.BlockingResources,
		Count:   max(apiErr.BlockingCount, len(apiErr.BlockingResources)),
	}, true
}

// ScheduleHeldByTracks reads err as a schedule delete NDManager refused with
// 409 FIRMWARE_SPEC_MANAGED because firmware tracks run their update windows
// on it. ok is false for any other error.
func ScheduleHeldByTracks(err error) (blocked DeleteBlocked, ok bool) {
	var apiErr *api.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != apiCodeFirmwareSpecManaged {
		return DeleteBlocked{}, false
	}
	tracks := firmwareTracksNamedBy(err)
	if len(tracks) == 0 {
		return DeleteBlocked{}, false
	}
	return DeleteBlocked{Message: apiErr.Message, Names: tracks, Count: len(tracks)}, true
}
