package coldmoon

import "testing"

func TestToInt32NonFiniteAndFiniteValues(t *testing.T) {
	InitializeConstants()
	agent := NewAgent()
	for _, tc := range []struct {
		name  string
		input Value
		want  JSInt
	}{
		{"NaN", NaNValue, 0},
		{"undefined", UndefinedValue, 0},
		{"infinity", InfinityValue, 0},
		{"negative infinity", NegativeInfinityValue, 0},
		{"zero", NewNumberValue(0), 0},
		{"positive fraction", NewNumberValue(42.9), 42},
		{"negative fraction", NewNumberValue(-42.9), -42},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := ToInt32(agent, tc.input)
			if got.IsAbrupt() || got.Data() != tc.want {
				t.Fatalf("ToInt32(%s) = %v, want %d", tc.name, got, tc.want)
			}
		})
	}
}
