package videoai

import "testing"

func TestFrameTimestamps(t *testing.T) {
	cases := []struct {
		name     string
		duration int
		count    int
		want     []float64
	}{
		{"three evenly spaced", 30, 3, []float64{7.5, 15, 22.5}},
		{"single frame", 10, 1, []float64{5}},
		{"zero duration falls back to first frame", 0, 3, []float64{0}},
		{"disabled", 30, 0, nil},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := frameTimestamps(tc.duration, tc.count)
			if len(got) != len(tc.want) {
				t.Fatalf("expected %v, got %v", tc.want, got)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("expected %v, got %v", tc.want, got)
				}
			}
		})
	}
}
