package coldmoon

import (
	"slices"
	"testing"
)

func TestReservedKeywordSetMatchesModernizedProfile(t *testing.T) {
	want := []string{
		"break",
		"case",
		"class",
		"const",
		"continue",
		"default",
		"else",
		"export",
		"false",
		"for",
		"function",
		"if",
		"import",
		"instanceof",
		"let",
		"new",
		"null",
		"return",
		"super",
		"switch",
		"this",
		"throw",
		"true",
		"try",
		"typeof",
		"while",
	}

	got := ReservedKeywords()
	if len(keywordsMap) != len(want) || !slices.Equal(got, want) {
		t.Fatalf("reserved keywords (%d, map=%d) = %v, want (%d) %v", len(got), len(keywordsMap), got, len(want), want)
	}
	for i, kw := range got {
		if _, ok := keywordsMap[kw]; !ok {
			t.Fatalf("keyword %q missing from keywordsMap", kw)
		}
		if i > 0 && got[i-1] >= kw {
			t.Fatalf("ReservedKeywords not strictly sorted/unique at index %d: %q >= %q", i, got[i-1], kw)
		}
	}
}
