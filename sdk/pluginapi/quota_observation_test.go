package pluginapi

import (
	"github.com/MoeForge/moego/json"
	"testing"
)

func TestQuotaBucketPreservesUnknownAndObservedZero(t *testing.T) {
	for _, test := range []struct {
		raw      string
		known    bool
		fraction float64
	}{
		{`{"window":"5h"}`, false, 0},
		{`{"remainingFraction":null}`, false, 0},
		{`{"remainingFraction":0}`, true, 0},
		{`{"remaining_fraction":0.5}`, true, .5},
		{`{"remainingFraction":0,"remainingFractionKnown":false}`, false, 0},
	} {
		// Reuse a destination to catch stale values across provider observations.
		b := QuotaBucket{RemainingFraction: 1}
		if err := json.Unmarshal([]byte(test.raw), &b); err != nil {
			t.Fatal(err)
		}
		if b.RemainingFractionKnown == nil || *b.RemainingFractionKnown != test.known || b.RemainingFraction != test.fraction {
			t.Fatalf("unexpected observation for %s: %+v", test.raw, b)
		}
		raw, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}
		var roundTrip QuotaBucket
		if err = json.Unmarshal(raw, &roundTrip); err != nil {
			t.Fatal(err)
		}
		if roundTrip.RemainingFractionKnown == nil || *roundTrip.RemainingFractionKnown != test.known {
			t.Fatalf("presence lost: %s", raw)
		}
	}
}

func TestQuotaBucketLegacyTypedZeroStillKnown(t *testing.T) {
	raw, err := json.Marshal(QuotaBucket{Window: "daily", RemainingFraction: 0})
	if err != nil {
		t.Fatal(err)
	}
	var b QuotaBucket
	if err = json.Unmarshal(raw, &b); err != nil {
		t.Fatal(err)
	}
	if b.RemainingFractionKnown == nil || !*b.RemainingFractionKnown {
		t.Fatalf("legacy zero lost: %s", raw)
	}
}
