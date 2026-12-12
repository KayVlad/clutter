package fsutil

import (
	"reflect"
	"sort"
	"testing"
)

func TestSmartNaturalSortEdgeCases(t *testing.T) {
	input := []string{
		"10", "1v10", "2", "1.10", "1", "01", "1.2", "1,2", "1v2", "１００", "２０",
	}
	sort.Slice(input, func(i, j int) bool { return NaturalLess(input[i], input[j]) })

	want := []string{
		"01", "1", "1,2", "1.2", "1.10", "1v2", "1v10", "2", "10", "２０", "１００",
	}
	if !reflect.DeepEqual(input, want) {
		t.Fatalf("smart number sort mismatch:\ngot:  %v\nwant: %v", input, want)
	}

	// Same edge cases with real file extensions (.txt)
	withExt := []string{"10.txt", "1v10.txt", "2.txt", "1.10.txt", "1.txt", "01.txt", "1.2.txt", "1,2.txt", "1v2.txt"}
	sort.Slice(withExt, func(i, j int) bool { return NaturalLess(withExt[i], withExt[j]) })
	wantExt := []string{"01.txt", "1.txt", "1,2.txt", "1.2.txt", "1.10.txt", "1v2.txt", "1v10.txt", "2.txt", "10.txt"}
	if !reflect.DeepEqual(withExt, wantExt) {
		t.Fatalf("smart extension sort mismatch:\ngot:  %v\nwant: %v", withExt, wantExt)
	}
}

func TestSmartSortJapaneseGojuonAndDiacritics(t *testing.T) {
	jp := []string{"ん", "き", "が", "か", "ア2", "あ10", "い", "ﾊﾟ", "は", "ば"}
	sort.Slice(jp, func(i, j int) bool { return NaturalLess(jp[i], jp[j]) })

	// Verify core Gojuon invariants:
	// ア2 before あ10 (katakana/hiragana folded + natural numbers)
	// あ/ア < い < か/が < き < は/ば/ぱ < ん
	idx := func(s string) int {
		for i, v := range jp {
			if v == s {
				return i
			}
		}
		return -1
	}
	if !(idx("ア2") < idx("あ10") && idx("あ10") < idx("い") &&
		idx("い") < idx("か") && idx("か") < idx("が") && idx("が") < idx("き") &&
		idx("き") < idx("は") && idx("は") < idx("ん")) {
		t.Fatalf("unexpected Japanese Gojuon order: %v", jp)
	}

	latin := []string{"caff", "café", "cafe"}
	sort.Slice(latin, func(i, j int) bool { return NaturalLess(latin[i], latin[j]) })
	if !(latin[0] == "cafe" && latin[1] == "café" && latin[2] == "caff") {
		t.Fatalf("unexpected Latin diacritic order: %v", latin)
	}
}
