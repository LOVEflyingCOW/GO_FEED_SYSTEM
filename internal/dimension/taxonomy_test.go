package dimension

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestTaxonomy_MapMatchesLongestKeyword(t *testing.T) {
	taxonomy := Default()
	cases := map[string]string{
		"海边露营":     "seaside",
		"海边露营攻略":   "seaside",
		"雨林探险":     "forest",
		"野生动物":     "wildlife",
		"猫咪日常":     "pets",
		"科技数码":     "tech",
		"徒步登山":     "outdoor",
		"完全无关":     "",
		"category": "",
	}
	for text, want := range cases {
		if got := taxonomy.Map(text); got != want {
			t.Fatalf("Map(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestTaxonomy_MapTextsDeduplicates(t *testing.T) {
	taxonomy := Default()
	got := taxonomy.MapTexts("海边", "沙滩", "露营", "科技", "人工智能")
	want := []string{"seaside", "outdoor", "tech"}
	if len(got) != len(want) {
		t.Fatalf("MapTexts = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("MapTexts = %v, want %v", got, want)
		}
	}
}

func TestTaxonomy_NormalizeFiltersAndSumsToOne(t *testing.T) {
	taxonomy := Default()
	got := taxonomy.Normalize(map[string]float64{
		"forest":  3,
		"pets":    1,
		"other":   5,
		"bogus":   2,
		"seaside": -1,
	})
	if len(got) != 2 {
		t.Fatalf("Normalize = %v, want 2 dimensions", got)
	}
	if math.Abs(got["forest"]-0.75) > 1e-9 || math.Abs(got["pets"]-0.25) > 1e-9 {
		t.Fatalf("Normalize = %v, want forest 0.75 / pets 0.25", got)
	}
	sum := 0.0
	for _, weight := range got {
		sum += weight
	}
	if math.Abs(sum-1) > 1e-9 {
		t.Fatalf("normalized sum = %f, want 1", sum)
	}
}

func TestTaxonomy_NormalizeEmpty(t *testing.T) {
	taxonomy := Default()
	if got := taxonomy.Normalize(nil); got != nil {
		t.Fatalf("Normalize(nil) = %v, want nil", got)
	}
	if got := taxonomy.Normalize(map[string]float64{"forest": 0}); got != nil {
		t.Fatalf("Normalize(zero) = %v, want nil", got)
	}
}

func TestNewAppendsOtherDimension(t *testing.T) {
	taxonomy := New([]Dimension{{Key: "custom", Name: "自定义"}})
	if !taxonomy.Has(OtherKey) {
		t.Fatal("expected other dimension to be appended")
	}
	if dim, ok := taxonomy.Lookup("custom"); !ok || dim.Name != "自定义" {
		t.Fatalf("custom dimension missing: %+v", dim)
	}
}

func TestDefaultHasRichDimensionCoverage(t *testing.T) {
	taxonomy := Default()
	count := len(taxonomy.All())
	if count < 50 {
		t.Fatalf("Default taxonomy has only %d dimensions, want >= 50", count)
	}
	for _, key := range []string{"nature", "pets", "food", "fitness", "music", "mobile_game", "pc_game", "anime", "tech", "gadget", "fashion", "travel_domestic", "car", "parenting", "comedy", "occult", OtherKey} {
		if !taxonomy.Has(key) {
			t.Fatalf("Default taxonomy missing key %q", key)
		}
	}
}

func TestFromFileYAML(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "custom.yaml")
	yaml := `
dimensions:
  - key: custom_sport
    name: 极限运动
    keywords: [极限运动, 跳伞, skydiving]
  - key: custom_ai
    name: 大模型
    keywords: [大模型, LLM, 机器学习]
`
	if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
		t.Fatalf("write yaml: %v", err)
	}
	taxonomy, err := FromFile(path)
	if err != nil {
		t.Fatalf("FromFile: %v", err)
	}
	if !taxonomy.Has("custom_sport") || !taxonomy.Has("custom_ai") {
		t.Fatalf("custom dimensions not loaded: %+v", taxonomy.All())
	}
	if got := taxonomy.Map("跳伞极限运动"); got != "custom_sport" {
		t.Fatalf("Map = %q, want custom_sport", got)
	}
	if !taxonomy.Has(OtherKey) {
		t.Fatal("expected other to be auto-appended")
	}
}

func TestFromFileJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "custom.json")
	json := `{"dimensions":[{"key":"x","name":"X","keywords":["x"]}]}`
	if err := os.WriteFile(path, []byte(json), 0o644); err != nil {
		t.Fatalf("write json: %v", err)
	}
	taxonomy, err := FromFile(path)
	if err != nil {
		t.Fatalf("FromFile json: %v", err)
	}
	if !taxonomy.Has("x") {
		t.Fatal("json dimension not loaded")
	}
}

func TestFromConfigFallsBackToDefault(t *testing.T) {
	taxonomy := FromConfig("/nonexistent/path/dimensions.yaml", nil)
	count := len(taxonomy.All())
	if count < 50 {
		t.Fatalf("FromConfig missing file didn't fall back: only %d dims", count)
	}
}

func TestFromConfigExtraList(t *testing.T) {
	taxonomy := FromConfig("", []Dimension{
		{Key: "only_custom", Name: "仅自定义", Keywords: []string{"only"}},
	})
	if !taxonomy.Has("only_custom") || len(taxonomy.All()) != 2 {
		t.Fatalf("FromConfig with extra list = %+v", taxonomy.All())
	}
}
