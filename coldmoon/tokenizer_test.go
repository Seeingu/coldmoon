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

	got := make([]string, 0, len(keywordsMap))
	for kw := range keywordsMap {
		got = append(got, kw)
	}
	slices.Sort(got)

	if !slices.Equal(got, want) {
		t.Fatalf("reserved keywords (%d) = %v, want (%d) %v", len(got), got, len(want), want)
	}
}
