package cli

import (
	"fmt"
	"strings"
	"unicode"
)

// escapeText shows control characters as codes such as \u001b and keeps tabs and
// line breaks. The codes are valid in JSON strings, so formatted JSON still
// decodes to the original values.
func escapeText(value string) string {
	var out strings.Builder
	out.Grow(len(value))
	for _, r := range value {
		if r != '\n' && r != '\t' && (unicode.IsControl(r) || r == '\u2028' || r == '\u2029') {
			fmt.Fprintf(&out, `\u%04x`, r)
		} else {
			out.WriteRune(r)
		}
	}
	return out.String()
}
