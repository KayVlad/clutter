package fsutil

import (
	"strings"
	"unicode"
)

// NaturalLess compares two paths or filenames using smart natural + Unicode/Japanese Gojuon collation:
// - Compares path segments independently, and compares file stems before extensions (so 1.txt < 1.2.txt < 1,2.txt)
// - Arbitrary-length integer runs compare by numeric value (1 < 2 < 10, 1.2 < 1.10, 1v2 < 1v10, 1,2 < 1,10)
// - Full-width digits (０-９) and letters (Ａ-Ｚ, ａ-ｚ) fold to ASCII
// - Leading zeros tie-break deterministically (01 < 1)
// - Japanese Katakana (full- & half-width) folds to Hiragana in Gojuon order, with dakuten/small kana grouped with base kana
// - Common Latin diacritics fold to base letters in primary pass, breaking ties cleanly in secondary pass
func NaturalLess(a, b string) bool {
	if a == b {
		return false
	}

	// Compare path segments one by one so directory names and filenames sort naturally
	if strings.ContainsRune(a, '/') || strings.ContainsRune(b, '/') {
		sa := strings.Split(a, "/")
		sb := strings.Split(b, "/")
		n := len(sa)
		if len(sb) < n {
			n = len(sb)
		}
		for i := 0; i < n; i++ {
			if sa[i] != sb[i] {
				return compareNameNatural(sa[i], sb[i])
			}
		}
		return len(sa) < len(sb)
	}

	return compareNameNatural(a, b)
}

func compareNameNatural(a, b string) bool {
	stemA, extA := splitFilenameStemExt(a)
	stemB, extB := splitFilenameStemExt(b)
	if stemA != stemB {
		return compareTokensNatural(stemA, stemB)
	}
	if extA != extB {
		return compareTokensNatural(extA, extB)
	}
	return strings.Compare(a, b) < 0
}

// splitFilenameStemExt splits a filename into stem and extension only when the suffix
// looks like an actual file extension (contains at least one letter, e.g. ".txt", ".jpg"),
// leaving numeric suffixes like "1.2" intact inside the stem.
func splitFilenameStemExt(name string) (string, string) {
	dot := strings.LastIndexByte(name, '.')
	if dot <= 0 || dot == len(name)-1 {
		return name, ""
	}
	ext := name[dot+1:]
	if len(ext) > 10 {
		return name, ""
	}
	hasLetter := false
	for _, r := range ext {
		if unicode.IsLetter(r) {
			hasLetter = true
		} else if !unicode.IsDigit(r) {
			return name, ""
		}
	}
	if !hasLetter {
		return name, ""
	}
	return name[:dot], name[dot:]
}

func compareTokensNatural(a, b string) bool {
	if a == b {
		return false
	}

	ra := []rune(a)
	rb := []rune(b)
	ia, ib := 0, 0

	for ia < len(ra) && ib < len(rb) {
		da, isNumA := digitVal(ra[ia])
		db, isNumB := digitVal(rb[ib])

		if isNumA && isNumB {
			_ = da
			_ = db
			// Consume full digit runs
			startA, startB := ia, ib
			for ia < len(ra) {
				if _, ok := digitVal(ra[ia]); !ok {
					break
				}
				ia++
			}
			for ib < len(rb) {
				if _, ok := digitVal(rb[ib]); !ok {
					break
				}
				ib++
			}
			if cmp := compareDigitRunPrimary(ra[startA:ia], rb[startB:ib]); cmp != 0 {
				return cmp < 0
			}
			continue
		}

		// Fold next primary character (handling half-width katakana dakuten pair)
		pa, stepA := primaryFoldRune(ra, ia)
		pb, stepB := primaryFoldRune(rb, ib)
		if pa != pb {
			return pa < pb
		}
		ia += stepA
		ib += stepB
	}

	if ia < len(ra) || ib < len(rb) {
		return ia == len(ra)
	}

	// Pass 2: deterministic secondary tie-breaker (leading zeros 01 < 1, Hiragana < Katakana, base < dakuten, case)
	ia, ib = 0, 0
	for ia < len(ra) && ib < len(rb) {
		_, isNumA := digitVal(ra[ia])
		_, isNumB := digitVal(rb[ib])
		if isNumA && isNumB {
			startA, startB := ia, ib
			for ia < len(ra) {
				if _, ok := digitVal(ra[ia]); !ok {
					break
				}
				ia++
			}
			for ib < len(rb) {
				if _, ok := digitVal(rb[ib]); !ok {
					break
				}
				ib++
			}
			// More leading zeros first: "01" < "1"
			lenA, lenB := ia-startA, ib-startB
			if lenA != lenB {
				return lenA > lenB
			}
			continue
		}

		if ra[ia] != rb[ib] {
			return secondaryWeight(ra[ia]) < secondaryWeight(rb[ib])
		}
		ia++
		ib++
	}

	return strings.Compare(a, b) < 0
}

func digitVal(r rune) (int, bool) {
	if r >= '0' && r <= '9' {
		return int(r - '0'), true
	}
	if r >= '０' && r <= '９' {
		return int(r - '０'), true
	}
	return 0, false
}

func compareDigitRunPrimary(a, b []rune) int {
	// Skip leading zeros
	i := 0
	for i < len(a) {
		if v, _ := digitVal(a[i]); v != 0 {
			break
		}
		i++
	}
	j := 0
	for j < len(b) {
		if v, _ := digitVal(b[j]); v != 0 {
			break
		}
		j++
	}
	sa, sb := a[i:], b[j:]
	if len(sa) != len(sb) {
		if len(sa) < len(sb) {
			return -1
		}
		return 1
	}
	for k := 0; k < len(sa); k++ {
		va, _ := digitVal(sa[k])
		vb, _ := digitVal(sb[k])
		if va != vb {
			if va < vb {
				return -1
			}
			return 1
		}
	}
	return 0
}

func primaryFoldRune(runes []rune, idx int) (rune, int) {
	r := runes[idx]
	step := 1

	// Fold full-width ASCII letters & punctuation (U+FF01..U+FF5E) to ASCII
	if r >= 0xFF01 && r <= 0xFF5E {
		r = r - 0xFEE0
	}
	// Full-width space to ASCII space
	if r == 0x3000 {
		r = ' '
	}

	// Fold half-width Katakana (U+FF66..U+FF9F) to Hiragana
	if r >= 0xFF66 && r <= 0xFF9F {
		r = halfWidthKanaToHiragana(r)
		// Consume trailing half-width dakuten/handakuten mark in primary pass
		if idx+1 < len(runes) && (runes[idx+1] == 0xFF9E || runes[idx+1] == 0xFF9F) {
			step = 2
		}
	}

	// Fold full-width Katakana (U+30A1..U+30F6) to Hiragana (U+3041..U+3096)
	if r >= 0x30A1 && r <= 0x30F6 {
		r = r - 0x60
	}

	// Fold Hiragana small kana & dakuten/handakuten to base Gojuon kana
	if r >= 0x3041 && r <= 0x3096 {
		return hiraganaBase(r), step
	}

	// Fold ASCII / Unicode uppercase + common Latin diacritics
	r = unicode.ToLower(r)
	if folded, ok := latinFold[r]; ok {
		return folded, step
	}
	return r, step
}

func secondaryWeight(r rune) rune {
	// Keep Hiragana before Katakana and base kana before dakuten
	if r >= 0x3041 && r <= 0x3096 {
		return r
	}
	if r >= 0x30A1 && r <= 0x30F6 {
		return r + 0x100
	}
	return r
}

func hiraganaBase(r rune) rune {
	switch r {
	case 'ぁ':
		return 'あ'
	case 'ぃ':
		return 'い'
	case 'ぅ', 'ゔ':
		return 'う'
	case 'ぇ':
		return 'え'
	case 'ぉ':
		return 'お'
	case 'が', 'ゕ':
		return 'か'
	case 'ぎ':
		return 'き'
	case 'ぐ':
		return 'く'
	case 'げ', 'ゖ':
		return 'け'
	case 'ご':
		return 'こ'
	case 'ざ':
		return 'さ'
	case 'じ':
		return 'し'
	case 'ず':
		return 'す'
	case 'ぜ':
		return 'せ'
	case 'ぞ':
		return 'そ'
	case 'だ':
		return 'た'
	case 'ぢ':
		return 'ち'
	case 'っ', 'づ':
		return 'つ'
	case 'で':
		return 'て'
	case 'ど':
		return 'と'
	case 'ば', 'ぱ':
		return 'は'
	case 'び', 'ぴ':
		return 'ひ'
	case 'ぶ', 'ぷ':
		return 'ふ'
	case 'べ', 'ぺ':
		return 'へ'
	case 'ぼ', 'ぽ':
		return 'ほ'
	case 'ゃ':
		return 'や'
	case 'ゅ':
		return 'ゆ'
	case 'ょ':
		return 'よ'
	case 'ゎ':
		return 'わ'
	default:
		return r
	}
}

var halfWidthKanaTable = map[rune]rune{
	'ｦ': 'を', 'ｧ': 'あ', 'ｨ': 'い', 'ｩ': 'う', 'ｪ': 'え', 'ｫ': 'お',
	'ｬ': 'や', 'ｭ': 'ゆ', 'ｮ': 'よ', 'ｯ': 'つ', 'ｰ': 'ー',
	'ｱ': 'あ', 'ｲ': 'い', 'ｳ': 'う', 'ｴ': 'え', 'ｵ': 'お',
	'ｶ': 'か', 'ｷ': 'き', 'ｸ': 'く', 'ｹ': 'け', 'ｺ': 'こ',
	'ｻ': 'さ', 'ｼ': 'し', 'ｽ': 'す', 'ｾ': 'せ', 'ｿ': 'そ',
	'ﾀ': 'た', 'ﾁ': 'ち', 'ﾂ': 'つ', 'ﾃ': 'て', 'ﾄ': 'と',
	'ﾅ': 'な', 'ﾆ': 'に', 'ﾇ': 'ぬ', 'ﾈ': 'ね', 'ﾉ': 'の',
	'ﾊ': 'は', 'ﾋ': 'ひ', 'ﾌ': 'ふ', 'ﾍ': 'へ', 'ﾎ': 'ほ',
	'ﾏ': 'ま', 'ﾐ': 'み', 'ﾑ': 'む', 'ﾒ': 'め', 'ﾓ': 'も',
	'ﾔ': 'や', 'ﾕ': 'ゆ', 'ﾖ': 'よ',
	'ﾗ': 'ら', 'ﾘ': 'り', 'ﾙ': 'る', 'ﾚ': 'れ', 'ﾛ': 'ろ',
	'ﾜ': 'わ', 'ﾝ': 'ん',
}

func halfWidthKanaToHiragana(r rune) rune {
	if h, ok := halfWidthKanaTable[r]; ok {
		return h
	}
	return r
}

var latinFold = map[rune]rune{
	'à': 'a', 'á': 'a', 'â': 'a', 'ã': 'a', 'ä': 'a', 'å': 'a', 'ā': 'a',
	'ç': 'c', 'ć': 'c', 'č': 'c',
	'è': 'e', 'é': 'e', 'ê': 'e', 'ë': 'e', 'ē': 'e',
	'ì': 'i', 'í': 'i', 'î': 'i', 'ï': 'i', 'ī': 'i',
	'ñ': 'n', 'ń': 'n',
	'ò': 'o', 'ó': 'o', 'ô': 'o', 'õ': 'o', 'ö': 'o', 'ø': 'o', 'ō': 'o',
	'ù': 'u', 'ú': 'u', 'û': 'u', 'ü': 'u', 'ū': 'u',
	'ý': 'y', 'ÿ': 'y',
	'ž': 'z', 'ź': 'z', 'ż': 'z',
	'š': 's', 'ś': 's', 'ß': 's',
}
