package storage

import (
	"bytes"
	"errors"
	"strings"
)

// Allowed maps canonical extensions to the magic byte signatures we accept.
// Entries with a nil signature mean "extension-only" (rare; used for CSV
// where the magic byte check is unreliable).
var allowed = map[string][][]byte{
	".pdf":  {[]byte("%PDF-")},
	".png":  {{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}},
	".jpg":  {{0xFF, 0xD8, 0xFF}},
	".jpeg": {{0xFF, 0xD8, 0xFF}},
	".gif":  {[]byte("GIF87a"), []byte("GIF89a")},
	".webp": {[]byte("RIFF")}, // further check: "WEBP" at offset 8
	".docx": {{0x50, 0x4B, 0x03, 0x04}},
	".xlsx": {{0x50, 0x4B, 0x03, 0x04}},
	".zip":  {{0x50, 0x4B, 0x03, 0x04}, {0x50, 0x4B, 0x05, 0x06}, {0x50, 0x4B, 0x07, 0x08}},
	".csv":  nil,
	".txt":  nil,
}

// ErrDisallowedType is returned when the extension + magic check fails.
var ErrDisallowedType = errors.New("unsupported file type")

// ExtensionAllowed reports whether ext (lowercased with leading dot) is in
// the whitelist.
func ExtensionAllowed(ext string) bool {
	_, ok := allowed[strings.ToLower(ext)]
	return ok
}

// ValidateMagic checks that the first bytes of the file match one of the
// known signatures for ext. If the entry is nil (signature-less), the check
// passes.
func ValidateMagic(ext string, head []byte) error {
	sigs, ok := allowed[strings.ToLower(ext)]
	if !ok {
		return ErrDisallowedType
	}
	if sigs == nil {
		return nil
	}
	for _, sig := range sigs {
		if len(head) >= len(sig) && bytes.Equal(head[:len(sig)], sig) {
			if strings.EqualFold(ext, ".webp") {
				if len(head) < 12 || string(head[8:12]) != "WEBP" {
					continue
				}
			}
			return nil
		}
	}
	return ErrDisallowedType
}

// AllowedExtensions returns the whitelist for error messages.
func AllowedExtensions() []string {
	out := make([]string, 0, len(allowed))
	for k := range allowed {
		out = append(out, k)
	}
	return out
}
