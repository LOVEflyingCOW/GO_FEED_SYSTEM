package videoai

import "testing"

func TestQualityFactor(t *testing.T) {
	cases := []struct {
		name  string
		score int
		want  float64
	}{
		{"negative clamps to 0.5", -20, 0.5},
		{"zero", 0, 0.5},
		{"middle", 50, 0.75},
		{"full", 100, 1.0},
		{"over 100 clamps to 1.0", 150, 1.0},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := QualityFactor(c.score); got != c.want {
				t.Fatalf("QualityFactor(%d) = %v, want %v", c.score, got, c.want)
			}
		})
	}
}

// 系数必须始终落在 [0.5, 1.0]：只降权、不放大，异常分值也不能突破边界
func TestQualityFactor_Range(t *testing.T) {
	for score := -50; score <= 150; score++ {
		factor := QualityFactor(score)
		if factor < 0.5 || factor > 1.0 {
			t.Fatalf("factor out of range for score %d: %v", score, factor)
		}
	}
}
