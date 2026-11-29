package password

import (
	"strings"
	"testing"
)

func TestGenerateFormat(t *testing.T) {
	for range 500 {
		pw := Generate()
		if len(pw) != 14 {
			t.Fatalf("length %d, want 14: %q", len(pw), pw)
		}
		blocks := strings.Split(pw, ".")
		if len(blocks) != 3 {
			t.Fatalf("want 3 blocks: %q", pw)
		}
		var lower, digits int
		for _, b := range blocks {
			if len(b) != 4 {
				t.Fatalf("block %q is not 4 characters: %q", b, pw)
			}
			for _, r := range b {
				switch {
				case strings.ContainsRune(genLower, r):
					lower++
				case strings.ContainsRune(genDigits, r):
					digits++
				default:
					t.Fatalf("character %q outside the pool: %q", r, pw)
				}
			}
		}
		if lower == 0 || digits == 0 {
			t.Fatalf("each class must appear at least once: %q", pw)
		}
	}
}

func TestGenerateAvoidsConfusableCharacters(t *testing.T) {
	for range 500 {
		if pw := Generate(); strings.ContainsAny(pw, "loyzLOYZ") {
			t.Fatalf("confusable or layout-dependent character in %q", pw)
		}
	}
}

// Every pool character shows up, and at every position: the mandatory
// characters must not stick to the front.
func TestGenerateUsesWholePoolEverywhere(t *testing.T) {
	seen := map[rune]bool{}
	digitAt := map[int]bool{}
	for range 2000 {
		raw := strings.ReplaceAll(Generate(), ".", "")
		for i, r := range raw {
			seen[r] = true
			if strings.ContainsRune(genDigits, r) {
				digitAt[i] = true
			}
		}
	}
	if len(seen) != len(genLower)+len(genDigits) {
		t.Fatalf("saw %d distinct characters, want %d", len(seen), len(genLower)+len(genDigits))
	}
	if len(digitAt) != genLength {
		t.Fatalf("digits appeared at %d positions, want %d", len(digitAt), genLength)
	}
}

func TestGenerateIsHashable(t *testing.T) {
	if _, err := Hash(Generate(), 4); err != nil {
		t.Fatal(err)
	}
}

func TestRandomIndexStaysInRange(t *testing.T) {
	for _, n := range []int{1, 2, 10, 22, 32} {
		for range 200 {
			if i := randomIndex(n); i < 0 || i >= n {
				t.Fatalf("randomIndex(%d) = %d", n, i)
			}
		}
	}
}
