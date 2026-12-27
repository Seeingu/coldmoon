package std

import (
	"html"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Seeingu/coldmoon/coldmoon"
)

var stringsExports = []string{
	"lines",
	"words",
	"trimPrefix",
	"trimSuffix",
	"cut",
	"cutPrefix",
	"cutSuffix",
	"count",
	"indent",
	"dedent",
	"wrap",
	"truncate",
	"reverse",
	"camelCase",
	"snakeCase",
	"kebabCase",
	"pascalCase",
	"titleCase",
	"isBlank",
	"isASCII",
	"escapeRegExp",
	"escapeHTML",
	"unescapeHTML",
	"splitN",
}

func splitIdentifierWords(s string) []string {
	var words []string
	var cur []rune
	runes := []rune(s)
	flush := func() {
		if len(cur) > 0 {
			words = append(words, strings.ToLower(string(cur)))
			cur = cur[:0]
		}
	}
	for i, r := range runes {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			flush()
			continue
		}
		if i > 0 && unicode.IsUpper(r) && len(cur) > 0 {
			prev := runes[i-1]
			nextIsLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && nextIsLower) {
				flush()
			}
		}
		cur = append(cur, r)
	}
	flush()
	return words
}

func capitalizeWord(w string) string {
	if w == "" {
		return ""
	}
	r, size := utf8.DecodeRuneInString(w)
	return string(unicode.ToUpper(r)) + w[size:]
}

func buildStringsModule(_ *Context) coldmoon.SyntheticModuleEvaluateFn {
	return func(realm *coldmoon.Realm) (map[string]coldmoon.Value, coldmoon.CompletionValue) {
		return map[string]coldmoon.Value{
			"lines": fnVal(realm, "lines", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "text")
				if !ok {
					return errCo
				}
				if s == "" {
					return newStringArray(realm, nil)
				}
				s = strings.ReplaceAll(s, "\r\n", "\n")
				s = strings.ReplaceAll(s, "\r", "\n")
				parts := strings.Split(s, "\n")
				if parts[len(parts)-1] == "" {
					parts = parts[:len(parts)-1]
				}
				return newStringArray(realm, parts)
			}),
			"words": fnVal(realm, "words", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "text")
				if !ok {
					return errCo
				}
				return newStringArray(realm, strings.Fields(s))
			}),
			"trimPrefix": fnVal(realm, "trimPrefix", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "text")
				if !ok {
					return errCo
				}
				prefix, errCo, ok := requireString(realm, args, 1, "prefix")
				if !ok {
					return errCo
				}
				return coldmoon.NewStringValue(strings.TrimPrefix(s, prefix))
			}),
			"trimSuffix": fnVal(realm, "trimSuffix", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "text")
				if !ok {
					return errCo
				}
				suffix, errCo, ok := requireString(realm, args, 1, "suffix")
				if !ok {
					return errCo
				}
				return coldmoon.NewStringValue(strings.TrimSuffix(s, suffix))
			}),
			"cut": fnVal(realm, "cut", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "text")
				if !ok {
					return errCo
				}
				sep, errCo, ok := requireString(realm, args, 1, "sep")
				if !ok {
					return errCo
				}
				before, after, found := strings.Cut(s, sep)
				obj := newPlainObject(realm)
				setProp(obj, "before", coldmoon.NewStringValue(before))
				setProp(obj, "after", coldmoon.NewStringValue(after))
				if found {
					setProp(obj, "found", coldmoon.TrueValue)
				} else {
					setProp(obj, "found", coldmoon.FalseValue)
				}
				return obj.ToValue()
			}),
			"cutPrefix": fnVal(realm, "cutPrefix", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "text")
				if !ok {
					return errCo
				}
				prefix, errCo, ok := requireString(realm, args, 1, "prefix")
				if !ok {
					return errCo
				}
				after, found := strings.CutPrefix(s, prefix)
				if !found {
					return coldmoon.UndefinedValue
				}
				return coldmoon.NewStringValue(after)
			}),
			"cutSuffix": fnVal(realm, "cutSuffix", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "text")
				if !ok {
					return errCo
				}
				suffix, errCo, ok := requireString(realm, args, 1, "suffix")
				if !ok {
					return errCo
				}
				before, found := strings.CutSuffix(s, suffix)
				if !found {
					return coldmoon.UndefinedValue
				}
				return coldmoon.NewStringValue(before)
			}),
			"count": fnVal(realm, "count", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "text")
				if !ok {
					return errCo
				}
				sub, errCo, ok := requireString(realm, args, 1, "sub")
				if !ok {
					return errCo
				}
				return coldmoon.NewNumberValue(coldmoon.JSNumber(strings.Count(s, sub)))
			}),
			"indent": fnVal(realm, "indent", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "text")
				if !ok {
					return errCo
				}
				prefix, errCo, ok := optString(realm, args, 1, "  ", "prefix")
				if !ok {
					return errCo
				}
				parts := strings.Split(s, "\n")
				for i, line := range parts {
					if line != "" {
						parts[i] = prefix + line
					}
				}
				return coldmoon.NewStringValue(strings.Join(parts, "\n"))
			}),
			"dedent": fnVal(realm, "dedent", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "text")
				if !ok {
					return errCo
				}
				parts := strings.Split(s, "\n")
				minIndent := -1
				for _, line := range parts {
					trimmed := strings.TrimLeft(line, " \t")
					if trimmed == "" {
						continue
					}
					ind := len(line) - len(trimmed)
					if minIndent == -1 || ind < minIndent {
						minIndent = ind
					}
				}
				if minIndent > 0 {
					for i, line := range parts {
						if len(line) >= minIndent && strings.TrimLeft(line[:minIndent], " \t") == "" {
							parts[i] = line[minIndent:]
						} else if strings.TrimSpace(line) == "" {
							parts[i] = ""
						}
					}
				}
				return coldmoon.NewStringValue(strings.Join(parts, "\n"))
			}),
			"wrap": fnVal(realm, "wrap", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "text")
				if !ok {
					return errCo
				}
				width, errCo, ok := requireInt(realm, args, 1, "width")
				if !ok {
					return errCo
				}
				if width <= 0 {
					return coldmoon.NewStringValue(s)
				}
				var out []string
				for _, para := range strings.Split(s, "\n") {
					words := strings.Fields(para)
					if len(words) == 0 {
						out = append(out, "")
						continue
					}
					line := words[0]
					lineLen := utf8.RuneCountInString(line)
					for _, w := range words[1:] {
						wl := utf8.RuneCountInString(w)
						if lineLen+1+wl > width {
							out = append(out, line)
							line = w
							lineLen = wl
						} else {
							line += " " + w
							lineLen += 1 + wl
						}
					}
					out = append(out, line)
				}
				return coldmoon.NewStringValue(strings.Join(out, "\n"))
			}),
			"truncate": fnVal(realm, "truncate", 3, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "text")
				if !ok {
					return errCo
				}
				maxLen, errCo, ok := requireInt(realm, args, 1, "maxLen")
				if !ok {
					return errCo
				}
				suffix, errCo, ok := optString(realm, args, 2, "...", "suffix")
				if !ok {
					return errCo
				}
				runes := []rune(s)
				if maxLen < 0 {
					maxLen = 0
				}
				if len(runes) <= maxLen {
					return coldmoon.NewStringValue(s)
				}
				sufRunes := []rune(suffix)
				if len(sufRunes) >= maxLen {
					return coldmoon.NewStringValue(string(sufRunes[:maxLen]))
				}
				return coldmoon.NewStringValue(string(runes[:maxLen-len(sufRunes)]) + suffix)
			}),
			"reverse": fnVal(realm, "reverse", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "text")
				if !ok {
					return errCo
				}
				r := []rune(s)
				for i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {
					r[i], r[j] = r[j], r[i]
				}
				return coldmoon.NewStringValue(string(r))
			}),
			"camelCase": fnVal(realm, "camelCase", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "text")
				if !ok {
					return errCo
				}
				words := splitIdentifierWords(s)
				for i := 1; i < len(words); i++ {
					words[i] = capitalizeWord(words[i])
				}
				return coldmoon.NewStringValue(strings.Join(words, ""))
			}),
			"snakeCase": fnVal(realm, "snakeCase", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "text")
				if !ok {
					return errCo
				}
				return coldmoon.NewStringValue(strings.Join(splitIdentifierWords(s), "_"))
			}),
			"kebabCase": fnVal(realm, "kebabCase", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "text")
				if !ok {
					return errCo
				}
				return coldmoon.NewStringValue(strings.Join(splitIdentifierWords(s), "-"))
			}),
			"pascalCase": fnVal(realm, "pascalCase", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "text")
				if !ok {
					return errCo
				}
				words := splitIdentifierWords(s)
				for i := range words {
					words[i] = capitalizeWord(words[i])
				}
				return coldmoon.NewStringValue(strings.Join(words, ""))
			}),
			"titleCase": fnVal(realm, "titleCase", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "text")
				if !ok {
					return errCo
				}
				parts := strings.Fields(s)
				for i, p := range parts {
					parts[i] = capitalizeWord(strings.ToLower(p))
				}
				return coldmoon.NewStringValue(strings.Join(parts, " "))
			}),
			"isBlank": fnVal(realm, "isBlank", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "text")
				if !ok {
					return errCo
				}
				if strings.TrimSpace(s) == "" {
					return coldmoon.TrueValue
				}
				return coldmoon.FalseValue
			}),
			"isASCII": fnVal(realm, "isASCII", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "text")
				if !ok {
					return errCo
				}
				for i := 0; i < len(s); i++ {
					if s[i] > 127 {
						return coldmoon.FalseValue
					}
				}
				return coldmoon.TrueValue
			}),
			"escapeRegExp": fnVal(realm, "escapeRegExp", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "text")
				if !ok {
					return errCo
				}
				return coldmoon.NewStringValue(regexp.QuoteMeta(s))
			}),
			"escapeHTML": fnVal(realm, "escapeHTML", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "text")
				if !ok {
					return errCo
				}
				return coldmoon.NewStringValue(html.EscapeString(s))
			}),
			"unescapeHTML": fnVal(realm, "unescapeHTML", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "text")
				if !ok {
					return errCo
				}
				return coldmoon.NewStringValue(html.UnescapeString(s))
			}),
			"splitN": fnVal(realm, "splitN", 3, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "text")
				if !ok {
					return errCo
				}
				sep, errCo, ok := requireString(realm, args, 1, "sep")
				if !ok {
					return errCo
				}
				n, errCo, ok := requireInt(realm, args, 2, "n")
				if !ok {
					return errCo
				}
				return newStringArray(realm, strings.SplitN(s, sep, n))
			}),
		}, coldmoon.CompletionValue{}
	}
}
