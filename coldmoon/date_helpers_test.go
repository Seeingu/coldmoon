package coldmoon

import (
	"math"
	"testing"
	"time"
)

func TestDateNowReturnsMilliseconds(t *testing.T) {
	InitializeConstants()
	agent := NewAgent()
	InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()

	before := time.Now().UnixMilli()
	nowVal, err := EvaluateSource(Source{Text: `Date.now()`, Name: "date-now.js", Kind: SourceScript}, realm)
	if err != nil {
		t.Fatalf("Date.now() failed: %v", err)
	}
	after := time.Now().UnixMilli()

	num, ok := nowVal.(*NumberValue)
	if !ok {
		t.Fatalf("Date.now() returned %T, want *NumberValue", nowVal)
	}
	got := int64(num.Data)
	if got < before-50 || got > after+50 {
		t.Fatalf("Date.now() = %d, want epoch milliseconds in [%d, %d]", got, before-50, after+50)
	}

	diffVal, err := EvaluateSource(Source{Text: `Math.abs(Date.now() - new Date().getTime()) < 1000`, Name: "date-now-cmp.js", Kind: SourceScript}, realm)
	if err != nil {
		t.Fatalf("Date.now() comparison failed: %v", err)
	}
	if b, ok := diffVal.(*BooleanValue); !ok || !b.Data {
		t.Fatalf("expected Date.now() to match new Date().getTime(), got %v", diffVal)
	}
}

// TestMakeFullYearTruncatesBeforeApplyingLegacyOffset verifies the Date
// constructor's special handling for finite years from 0 through 99.
func TestMakeFullYearTruncatesBeforeApplyingLegacyOffset(t *testing.T) {
	tests := []struct {
		name string
		year JSNumber
		want JSNumber
	}{
		{name: "positive fractional legacy year", year: 1.9, want: 1901},
		{name: "upper legacy boundary", year: 99.9, want: 1999},
		{name: "outside legacy range", year: 100.9, want: 100},
		{name: "negative fractional year", year: -1.9, want: -1},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := MakeFullYear(test.year); got != test.want {
				t.Fatalf("MakeFullYear(%v) = %v, want %v", test.year, got, test.want)
			}
		})
	}
	if got := MakeFullYear(JSNumber(math.NaN())); !got.IsNaN() {
		t.Fatalf("MakeFullYear(NaN) = %v, want NaN", got)
	}
}
