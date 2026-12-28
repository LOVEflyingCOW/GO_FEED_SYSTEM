package config

import "testing"

func TestParseSynonyms(t *testing.T) {
	got := ParseSynonyms([]string{
		"露营:野营, 帐篷 ,野营",
		"健身:锻炼,训练",
		"invalid-entry",
		":空原词",
		"美食:",
	})

	if len(got) != 2 {
		t.Fatalf("got %d keys, want 2: %#v", len(got), got)
	}
	if alternatives := got["露营"]; len(alternatives) != 2 || alternatives[0] != "野营" || alternatives[1] != "帐篷" {
		t.Fatalf("露营 synonyms = %#v", alternatives)
	}
	if alternatives := got["健身"]; len(alternatives) != 2 {
		t.Fatalf("健身 synonyms = %#v", alternatives)
	}
}
