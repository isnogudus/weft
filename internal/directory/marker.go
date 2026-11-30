package directory

import (
	"strings"
	"time"
)

// The activation marker is how weft notes in a user's entry that an activation
// link is outstanding (config activation_marker_attr). It is one value of an
// ordinary attribute:
//
//	weft-activation:2026-12-06T00:00:00Z
//
// The time is the link's expiry. The value says nothing else -- no token, no
// part of the link -- so reading it reveals only that the account has not been
// activated yet. It is display only: whether a link still works is decided by
// userPassword and the link's own expiry, never by the marker.

// activationMarkerPrefix identifies weft's values among whatever else the
// attribute holds.
const activationMarkerPrefix = "weft-activation:"

// ActivationMarker returns the marker value for a link expiring at expires.
func ActivationMarker(expires time.Time) string {
	return activationMarkerPrefix + expires.UTC().Format(time.RFC3339)
}

// SplitActivationMarker takes the values of the marker attribute apart: the
// expiry weft noted (zero if there is no marker) and the values that are not
// weft's, which every write of the attribute must keep. marked reports whether
// any value was weft's, including one whose time does not parse -- such a
// value is dropped on the next write but counts as no pending activation.
// Several markers should not happen; the latest expiry wins.
func SplitActivationMarker(values []string) (expires time.Time, others []string, marked bool) {
	for _, v := range values {
		if len(v) < len(activationMarkerPrefix) ||
			!strings.EqualFold(v[:len(activationMarkerPrefix)], activationMarkerPrefix) {
			others = append(others, v)
			continue
		}
		marked = true
		t, err := time.Parse(time.RFC3339, v[len(activationMarkerPrefix):])
		if err == nil && t.After(expires) {
			expires = t
		}
	}
	return expires, others, marked
}
