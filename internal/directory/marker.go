package directory

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"
)

// The activation marker is how weft notes in a user's entry where the account
// stands with its activation link (config activation marker attribute). It is one
// value of an ordinary attribute, in one of two forms:
//
//	weft-activation:2026-12-06T00:00:00Z                 a link is outstanding until then
//	weft-activated:2026-12-02T11:04:31Z:9f2c...(32 hex)  a link was redeemed at that time
//
// The first is written by the admin when a link is issued, the second by the
// user in the modify that sets their password on activation. The values say
// nothing else -- no token, no part of the link. They are display only:
// whether a link works is decided by userPassword and the link's own expiry,
// never by the marker.
//
// The user may write the attribute, so the second form is signed: its last
// part is a MAC over the uid and the time, keyed from activation secret (see
// MarkerKey). weft reports an activation time only if that MAC fits. A user
// can therefore remove the note, or put back an earlier note of the same uid,
// but cannot make up a time.

// Prefixes that identify weft's values among whatever else the attribute
// holds.
const (
	activationMarkerPrefix = "weft-activation:"
	activatedMarkerPrefix  = "weft-activated:"
)

// markerKeyLabel separates the marker key from everything else derived from
// activation secret. It contains no ".", which every input of the link's bind
// password derivation does.
const markerKeyLabel = "weft activated marker v1"

// markerMACLen is the number of MAC bytes a note carries (hex encoded).
const markerMACLen = 16

// MarkerKey signs the note of a redeemed link. The zero value signs and
// verifies nothing: without it no activation time is written or reported.
type MarkerKey []byte

// NewMarkerKey derives the key from activation secret. An empty secret --
// activation links are off -- gives the zero key.
func NewMarkerKey(secret string) MarkerKey {
	if secret == "" {
		return nil
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(markerKeyLabel))
	return mac.Sum(nil)
}

// mac returns the signature of "uid was activated at at", in lower-case hex.
// The uid goes in lower case, as directories compare it; the time in the one
// spelling ActivatedMarker writes.
func (k MarkerKey) mac(uid string, at time.Time) string {
	m := hmac.New(sha256.New, k)
	m.Write([]byte(strings.ToLower(uid)))
	m.Write([]byte{0})
	m.Write([]byte(at.UTC().Format(time.RFC3339)))
	return hex.EncodeToString(m.Sum(nil)[:markerMACLen])
}

// ActivationMarker returns the marker value for a link expiring at expires.
func ActivationMarker(expires time.Time) string {
	return activationMarkerPrefix + expires.UTC().Format(time.RFC3339)
}

// ActivatedMarker returns the marker value for a link of uid redeemed at at.
// It is empty for the zero key: an unsigned note would be worth nothing.
func ActivatedMarker(at time.Time, uid string, key MarkerKey) string {
	if len(key) == 0 {
		return ""
	}
	at = at.UTC().Truncate(time.Second)
	return activatedMarkerPrefix + at.Format(time.RFC3339) + ":" + key.mac(uid, at)
}

// activatedNote is one "link redeemed" value as found in the attribute, not
// yet verified.
type activatedNote struct {
	at  time.Time
	mac string
}

// Markers is what the marker attribute of one entry says.
type Markers struct {
	// Expires is the expiry of the outstanding link; zero if there is none.
	Expires time.Time
	// Pending reports whether a "link outstanding" value is present, including
	// one whose time does not parse. Such a value counts as no pending
	// activation, but is weft's and is dropped on the next write.
	Pending bool
	// Others are the values that are not weft's. Every write of the attribute
	// must keep them.
	Others []string
	// notes are the "link redeemed" values that parse. Whether one counts is
	// for Activated to say.
	notes []activatedNote
}

// ParseMarkers takes the values of the marker attribute apart. Several
// "link outstanding" values should not happen; the latest time wins.
func ParseMarkers(values []string) Markers {
	var m Markers
	for _, v := range values {
		switch {
		case hasFoldPrefix(v, activationMarkerPrefix):
			m.Pending = true
			if t, err := parseMarkerTime(v[len(activationMarkerPrefix):]); err == nil && t.After(m.Expires) {
				m.Expires = t
			}
		case hasFoldPrefix(v, activatedMarkerPrefix):
			// The time contains colons itself; the MAC is what follows the
			// last one.
			rest := v[len(activatedMarkerPrefix):]
			i := strings.LastIndexByte(rest, ':')
			if i < 0 {
				continue
			}
			if t, err := parseMarkerTime(rest[:i]); err == nil {
				m.notes = append(m.notes, activatedNote{at: t, mac: strings.ToLower(rest[i+1:])})
			}
		default:
			m.Others = append(m.Others, v)
		}
	}
	return m
}

// Activated returns when uid redeemed a link: the time of the latest note
// whose MAC fits uid and key. It is zero if there is none -- nothing was
// noted, the note was written for another uid or under another
// activation secret, or somebody made it up.
func (m Markers) Activated(uid string, key MarkerKey) time.Time {
	var at time.Time
	if len(key) == 0 {
		return at
	}
	for _, n := range m.notes {
		if n.at.After(at) && hmac.Equal([]byte(n.mac), []byte(key.mac(uid, n.at))) {
			at = n.at
		}
	}
	return at
}

// WithPending returns the attribute values for an entry whose link is
// outstanding until expires. An earlier activation is no longer noted: the
// account is back to waiting for its user.
func (m Markers) WithPending(expires time.Time) []string {
	return append(m.others(), ActivationMarker(expires))
}

// WithActivated returns the attribute values for the entry of uid once its
// link was redeemed at at.
func (m Markers) WithActivated(at time.Time, uid string, key MarkerKey) []string {
	return appendNote(m.others(), at, uid, key)
}

// WithoutPending returns the attribute values for the entry of uid once a
// password was set by other means than the link: nothing is outstanding any
// more, and what is known about an earlier activation stays. Notes that do not
// verify are dropped.
func (m Markers) WithoutPending(uid string, key MarkerKey) []string {
	return appendNote(m.others(), m.Activated(uid, key), uid, key)
}

// Renamed returns the attribute values for an entry that changes its uid from
// oldUID to newUID. The note of an activation is signed for the uid, so it is
// signed anew -- if it was valid for the old one. changed is false if there is
// no such note and the values can stay as they are.
func (m Markers) Renamed(oldUID, newUID string, key MarkerKey) (values []string, changed bool) {
	at := m.Activated(oldUID, key)
	if at.IsZero() {
		return nil, false
	}
	values = m.others()
	if !m.Expires.IsZero() {
		values = append(values, ActivationMarker(m.Expires))
	}
	return appendNote(values, at, newUID, key), true
}

// appendNote adds the note of an activation at at, if there is one to add.
func appendNote(values []string, at time.Time, uid string, key MarkerKey) []string {
	if at.IsZero() || len(key) == 0 {
		return values
	}
	return append(values, ActivatedMarker(at, uid, key))
}

// others returns a copy of Others that callers may append to.
func (m Markers) others() []string {
	return append([]string(nil), m.Others...)
}

// parseMarkerTime reads the time of a marker value. Directories may fold the
// case of attribute values, and RFC 3339 wants its "T" and "Z" in upper case.
func parseMarkerTime(s string) (time.Time, error) {
	return time.Parse(time.RFC3339, strings.ToUpper(s))
}

// hasFoldPrefix reports whether s starts with prefix, ignoring case:
// directories may fold the case of attribute values.
func hasFoldPrefix(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}
