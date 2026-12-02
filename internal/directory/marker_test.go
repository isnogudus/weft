package directory

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

var testKey = NewMarkerKey("test-activation-secret-0123456789abcdef")

func TestActivationMarker(t *testing.T) {
	exp := time.Date(2026, 12, 6, 1, 0, 0, 0, time.FixedZone("CET", 3600))
	v := ActivationMarker(exp)
	if v != "weft-activation:2026-12-06T00:00:00Z" {
		t.Fatalf("marker = %q", v)
	}
	m := ParseMarkers([]string{v})
	if !m.Pending || !m.Expires.Equal(exp) || m.Others != nil || !m.Activated("alice", testKey).IsZero() {
		t.Fatalf("round trip: %+v", m)
	}
}

func TestActivatedMarker(t *testing.T) {
	at := time.Date(2026, 12, 2, 12, 4, 31, 987654321, time.FixedZone("CET", 3600))
	v := ActivatedMarker(at, "alice", testKey)
	const prefix = "weft-activated:2026-12-02T11:04:31Z:"
	if !strings.HasPrefix(v, prefix) || len(v) != len(prefix)+32 {
		t.Fatalf("marker = %q", v)
	}
	m := ParseMarkers([]string{v})
	if m.Pending || !m.Expires.IsZero() || m.Others != nil {
		t.Fatalf("round trip: %+v", m)
	}
	if got := m.Activated("alice", testKey); !got.Equal(at.Truncate(time.Second)) {
		t.Fatalf("activated = %v", got)
	}
	// The uid is compared the way a directory compares it.
	if m.Activated("Alice", testKey).IsZero() {
		t.Error("uid in another case does not verify")
	}
	// A directory that folds the case of values does not break the note.
	for _, folded := range []string{strings.ToUpper(v), strings.ToLower(v)} {
		if got := ParseMarkers([]string{folded}).Activated("alice", testKey); !got.Equal(at.Truncate(time.Second)) {
			t.Errorf("%q: activated = %v", folded, got)
		}
	}
}

// The user may write the attribute. What weft reports is only what weft
// signed, for this uid and this time.
func TestActivatedNeedsTheSignature(t *testing.T) {
	at := time.Date(2026, 12, 2, 11, 4, 31, 0, time.UTC)
	genuine := ActivatedMarker(at, "alice", testKey)
	mac := genuine[strings.LastIndexByte(genuine, ':')+1:]
	for name, v := range map[string]string{
		"no signature":      "weft-activated:2026-12-02T11:04:31Z",
		"empty signature":   "weft-activated:2026-12-02T11:04:31Z:",
		"made up signature": "weft-activated:2026-12-02T11:04:31Z:" + strings.Repeat("0", 32),
		"another time":      "weft-activated:2025-01-01T00:00:00Z:" + mac,
		"truncated":         genuine[:len(genuine)-1],
		"unparseable time":  "weft-activated:yesterday:" + mac,
	} {
		if got := ParseMarkers([]string{v}).Activated("alice", testKey); !got.IsZero() {
			t.Errorf("%s: activated = %v", name, got)
		}
	}
	m := ParseMarkers([]string{genuine})
	if !m.Activated("bob", testKey).IsZero() {
		t.Error("a note copied from another uid verifies")
	}
	if !m.Activated("alice", NewMarkerKey("another-activation-secret-0123456789ab")).IsZero() {
		t.Error("a note verifies under another secret")
	}
	if !m.Activated("alice", nil).IsZero() {
		t.Error("a note verifies without a key")
	}
	// A made-up later note next to the real one does not hide it.
	forged := "weft-activated:2030-01-01T00:00:00Z:" + mac
	if got := ParseMarkers([]string{forged, genuine}).Activated("alice", testKey); !got.Equal(at) {
		t.Errorf("genuine note next to a forged one: activated = %v", got)
	}
}

// Without activation_secret there is no key, and then no note: an unsigned
// one would be worth nothing.
func TestNoMarkerKey(t *testing.T) {
	if k := NewMarkerKey(""); k != nil {
		t.Fatalf("key for an empty secret: %x", k)
	}
	at := time.Date(2026, 12, 2, 11, 4, 31, 0, time.UTC)
	if v := ActivatedMarker(at, "alice", nil); v != "" {
		t.Errorf("marker without a key: %q", v)
	}
	if got := (Markers{Others: []string{"retail"}}).WithActivated(at, "alice", nil); !reflect.DeepEqual(got, []string{"retail"}) {
		t.Errorf("values without a key: %q", got)
	}
}

func TestParseMarkers(t *testing.T) {
	early := "weft-activation:2026-12-01T00:00:00Z"
	late := "WEFT-Activation:2026-12-06T00:00:00Z" // directories may fold case
	doneAt := time.Date(2026, 12, 2, 11, 4, 31, 0, time.UTC)
	done := ActivatedMarker(doneAt, "alice", testKey)
	for name, tc := range map[string]struct {
		in        []string
		expires   string
		activated string
		others    []string
		pending   bool
	}{
		"nothing":            {nil, "", "", nil, false},
		"foreign values":     {[]string{"retail", "weft"}, "", "", []string{"retail", "weft"}, false},
		"marker among them":  {[]string{"retail", early}, "2026-12-01T00:00:00Z", "", []string{"retail"}, true},
		"latest expiry wins": {[]string{early, late}, "2026-12-06T00:00:00Z", "", nil, true},
		"unparseable marker": {[]string{"weft-activation:soon", "retail"}, "", "", []string{"retail"}, true},
		"prefix only":        {[]string{"weft-activation:"}, "", "", nil, true},
		"folded expiry":      {[]string{"weft-activation:2026-12-01t00:00:00z"}, "2026-12-01T00:00:00Z", "", nil, true},
		"activated":          {[]string{"retail", done}, "", "2026-12-02T11:04:31Z", []string{"retail"}, false},
		"unsigned note":      {[]string{"weft-activated:2026-12-02T11:04:31Z", "retail"}, "", "", []string{"retail"}, false},
		"both":               {[]string{done, late}, "2026-12-06T00:00:00Z", "2026-12-02T11:04:31Z", nil, true},
	} {
		m := ParseMarkers(tc.in)
		parse := func(s string) time.Time {
			if s == "" {
				return time.Time{}
			}
			v, _ := time.Parse(time.RFC3339, s)
			return v
		}
		if !m.Expires.Equal(parse(tc.expires)) || !m.Activated("alice", testKey).Equal(parse(tc.activated)) ||
			!reflect.DeepEqual(m.Others, tc.others) || m.Pending != tc.pending {
			t.Errorf("%s: got %+v", name, m)
		}
	}
}

// Every rewrite keeps what is not weft's and holds at most one value of
// weft's own.
func TestMarkersRewrite(t *testing.T) {
	exp := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	at := time.Date(2026, 12, 2, 11, 4, 31, 0, time.UTC)
	later := at.Add(48 * time.Hour)
	note := ActivatedMarker(at, "alice", testKey)

	pending := ParseMarkers([]string{"retail", ActivationMarker(exp)})
	if got := pending.WithActivated(at, "alice", testKey); !reflect.DeepEqual(got, []string{"retail", note}) {
		t.Errorf("activation: %q", got)
	}
	if got := pending.WithoutPending("alice", testKey); !reflect.DeepEqual(got, []string{"retail"}) {
		t.Errorf("password set on a pending account: %q", got)
	}

	activated := ParseMarkers([]string{"retail", note})
	// A password change later on does not forget when the account was activated.
	if got := activated.WithoutPending("alice", testKey); !reflect.DeepEqual(got, []string{"retail", note}) {
		t.Errorf("password set on an activated account: %q", got)
	}
	// A new link puts the account back to waiting.
	if got := activated.WithPending(exp); !reflect.DeepEqual(got, []string{"retail", ActivationMarker(exp)}) {
		t.Errorf("new link: %q", got)
	}
	if got := activated.WithActivated(later, "alice", testKey); !reflect.DeepEqual(got, []string{"retail", ActivatedMarker(later, "alice", testKey)}) {
		t.Errorf("second activation: %q", got)
	}
	// What does not verify is not carried along.
	forged := ParseMarkers([]string{"retail", "weft-activated:2030-01-01T00:00:00Z:" + strings.Repeat("0", 32), ActivationMarker(exp)})
	if got := forged.WithoutPending("alice", testKey); !reflect.DeepEqual(got, []string{"retail"}) {
		t.Errorf("forged note kept: %q", got)
	}

	// The rewrites must not write into the parsed value's backing array.
	m := ParseMarkers([]string{"a", "b", ActivationMarker(exp)})
	_ = m.WithPending(exp)
	_ = m.WithActivated(at, "alice", testKey)
	if !reflect.DeepEqual(m.Others, []string{"a", "b"}) {
		t.Errorf("Others changed: %q", m.Others)
	}
	if got := (Markers{}).WithoutPending("alice", testKey); len(got) != 0 {
		t.Errorf("empty: %q", got)
	}
}

// The signature names the uid, so a rename signs the note anew -- but only a
// note that was good for the old name.
func TestMarkersRenamed(t *testing.T) {
	at := time.Date(2026, 12, 2, 11, 4, 31, 0, time.UTC)
	exp := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)

	m := ParseMarkers([]string{"retail", ActivatedMarker(at, "alice", testKey)})
	got, changed := m.Renamed("alice", "alicia", testKey)
	if !changed || !reflect.DeepEqual(got, []string{"retail", ActivatedMarker(at, "alicia", testKey)}) {
		t.Fatalf("renamed: %q, %v", got, changed)
	}
	after := ParseMarkers(got)
	if !after.Activated("alicia", testKey).Equal(at) || !after.Activated("alice", testKey).IsZero() {
		t.Errorf("after the rename: %+v", after)
	}

	for name, values := range map[string][]string{
		"nothing noted":   {"retail"},
		"pending only":    {ActivationMarker(exp)},
		"note of another": {ActivatedMarker(at, "bob", testKey)},
		"made up":         {"weft-activated:2026-12-02T11:04:31Z:" + strings.Repeat("0", 32)},
		"unsigned":        {"weft-activated:2026-12-02T11:04:31Z"},
	} {
		if got, changed := ParseMarkers(values).Renamed("alice", "alicia", testKey); changed || got != nil {
			t.Errorf("%s: %q, %v", name, got, changed)
		}
	}
	// An outstanding link's marker is not lost on the way.
	both := ParseMarkers([]string{ActivationMarker(exp), ActivatedMarker(at, "alice", testKey)})
	if got, _ := both.Renamed("alice", "alicia", testKey); !reflect.DeepEqual(got, []string{ActivationMarker(exp), ActivatedMarker(at, "alicia", testKey)}) {
		t.Errorf("pending and activated: %q", got)
	}
}
