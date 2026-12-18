/*
 * @file strings.go
 * @brief Decoding of PHP string literals: escape sequences of single-quoted, double-quoted and heredoc strings.
 * @author Santiago Caicedo
 */

package phpfrontend

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// decodeSingleQuoted returns the value of the body of a single-quoted
// string, where only \\ and \' are escapes.
func decodeSingleQuoted(body string) string {
	if !strings.Contains(body, `\`) {
		return body
	}
	var b strings.Builder
	for i := 0; i < len(body); i++ {
		if body[i] == '\\' && i+1 < len(body) && (body[i+1] == '\\' || body[i+1] == '\'') {
			i++
		}
		b.WriteByte(body[i])
	}
	return b.String()
}

// decodeEscape returns the value of one escape sequence of a double-quoted
// string or heredoc, such as \n, \x41, \101 or \u{1F600}. A sequence PHP
// does not recognize stands for itself.
func decodeEscape(seq string) string {
	if len(seq) < 2 || seq[0] != '\\' {
		return seq
	}
	switch seq[1] {
	case 'n':
		return "\n"
	case 't':
		return "\t"
	case 'r':
		return "\r"
	case 'v':
		return "\v"
	case 'e':
		return "\x1b"
	case 'f':
		return "\f"
	case '\\', '$', '"', '`':
		return seq[1:2]
	case 'x':
		if v, err := strconv.ParseUint(seq[2:], 16, 8); err == nil {
			return string([]byte{byte(v)})
		}
	case 'u':
		if strings.HasPrefix(seq, `\u{`) && strings.HasSuffix(seq, "}") {
			if v, err := strconv.ParseUint(seq[3:len(seq)-1], 16, 32); err == nil && v <= utf8.MaxRune {
				return string(rune(v))
			}
		}
	default:
		if seq[1] >= '0' && seq[1] <= '7' {
			if v, err := strconv.ParseUint(seq[1:], 8, 16); err == nil {
				return string([]byte{byte(v & 0xff)}) // #nosec G115 -- PHP keeps the low byte of an octal escape
			}
		}
	}
	return seq
}
