package domain

// IsHanzi reports whether r is a CJK Unified Ideograph (including extensions and compatibility ideographs).
func IsHanzi(r rune) bool {
	return (r >= 0x4E00 && r <= 0x9FFF) ||
		(r >= 0x3400 && r <= 0x4DBF) ||
		(r >= 0x20000 && r <= 0x323AF) ||
		(r >= 0xF900 && r <= 0xFAFF)
}

// ExtractHanziRunes returns all Hanzi runes in s in order of appearance.
func ExtractHanziRunes(s string) []rune {
	var runes []rune
	for _, r := range s {
		if IsHanzi(r) {
			runes = append(runes, r)
		}
	}
	return runes
}
