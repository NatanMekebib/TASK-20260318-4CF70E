package crypto

import (
	"strings"
	"unicode/utf8"
)

// MaskPhone returns a desensitized phone number: first 3 and last 2 digits
// visible, middle replaced by '*'. Empty input returns "".
func MaskPhone(v string) string {
	if v == "" {
		return ""
	}
	digits := []rune(v)
	if len(digits) <= 5 {
		return strings.Repeat("*", len(digits))
	}
	return string(digits[:3]) + strings.Repeat("*", len(digits)-5) + string(digits[len(digits)-2:])
}

// MaskIDNumber shows the first 2 and last 2 characters, masking the middle.
func MaskIDNumber(v string) string {
	if v == "" {
		return ""
	}
	n := utf8.RuneCountInString(v)
	if n <= 4 {
		return strings.Repeat("*", n)
	}
	runes := []rune(v)
	return string(runes[:2]) + strings.Repeat("*", n-4) + string(runes[n-2:])
}

// MaskEmail keeps the first character and domain visible.
func MaskEmail(v string) string {
	at := strings.IndexByte(v, '@')
	if at <= 0 {
		return v
	}
	user := v[:at]
	domain := v[at:]
	if len(user) == 1 {
		return "*" + domain
	}
	return string(user[0]) + strings.Repeat("*", len(user)-1) + domain
}
