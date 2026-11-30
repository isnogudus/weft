package directory

import (
	"reflect"
	"testing"
	"time"
)

func TestActivationMarker(t *testing.T) {
	exp := time.Date(2026, 12, 6, 1, 0, 0, 0, time.FixedZone("CET", 3600))
	v := ActivationMarker(exp)
	if v != "weft-activation:2026-12-06T00:00:00Z" {
		t.Fatalf("marker = %q", v)
	}
	got, others, marked := SplitActivationMarker([]string{v})
	if !marked || !got.Equal(exp) || others != nil {
		t.Fatalf("round trip: %v, %v, %v", got, others, marked)
	}
}

func TestSplitActivationMarker(t *testing.T) {
	early := "weft-activation:2026-12-01T00:00:00Z"
	late := "WEFT-Activation:2026-12-06T00:00:00Z" // directories may fold case
	for name, tc := range map[string]struct {
		in      []string
		expires string
		others  []string
		marked  bool
	}{
		"nothing":            {nil, "", nil, false},
		"foreign values":     {[]string{"retail", "weft"}, "", []string{"retail", "weft"}, false},
		"marker among them":  {[]string{"retail", early}, "2026-12-01T00:00:00Z", []string{"retail"}, true},
		"latest expiry wins": {[]string{early, late}, "2026-12-06T00:00:00Z", nil, true},
		"unparseable marker": {[]string{"weft-activation:soon", "retail"}, "", []string{"retail"}, true},
		"prefix only":        {[]string{"weft-activation:"}, "", nil, true},
	} {
		got, others, marked := SplitActivationMarker(tc.in)
		var want time.Time
		if tc.expires != "" {
			want, _ = time.Parse(time.RFC3339, tc.expires)
		}
		if !got.Equal(want) || !reflect.DeepEqual(others, tc.others) || marked != tc.marked {
			t.Errorf("%s: got %v, %v, %v", name, got, others, marked)
		}
	}
}
