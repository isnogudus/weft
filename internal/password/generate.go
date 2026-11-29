package password

import (
	"crypto/rand"
	"encoding/binary"
	"strings"
)

// Generated passwords follow password-generator's "-wd -l 12": 12 characters
// from lowercase letters and digits, at least one of each class, shown in
// blocks of four joined by "." (e.g. "k3pa.7xmq.e2tn"). The dots are part of
// the password. 60 bits of entropy (12 characters from a pool of 32) -- ample
// behind bcrypt, which weft always writes.
const (
	// genLower has no easily confused letters (l, o), so 0 and 1 stay
	// unambiguous, and no y/z, which QWERTY and QWERTZ keyboards swap.
	genLower  = "abcdefghijkmnpqrstuvwx"
	genDigits = "0123456789"

	genLength    = 12
	genBlockSize = 4
	genSeparator = "."
)

// Generate returns a new random password: one mandatory character per class,
// the rest from the combined pool, shuffled so the mandatory characters have no
// fixed position.
func Generate() string {
	classes := []string{genLower, genDigits}
	pool := strings.Join(classes, "")

	chars := make([]byte, 0, genLength)
	for _, c := range classes {
		chars = append(chars, c[randomIndex(len(c))])
	}
	for len(chars) < genLength {
		chars = append(chars, pool[randomIndex(len(pool))])
	}
	// Fisher-Yates shuffle
	for i := len(chars) - 1; i > 0; i-- {
		j := randomIndex(i + 1)
		chars[i], chars[j] = chars[j], chars[i]
	}

	var b strings.Builder
	for i := 0; i < len(chars); i += genBlockSize {
		if i > 0 {
			b.WriteString(genSeparator)
		}
		b.Write(chars[i:min(i+genBlockSize, len(chars))])
	}
	return b.String()
}

// randomIndex returns a uniformly distributed integer in [0, n), using
// rejection sampling to avoid modulo bias.
func randomIndex(n int) int {
	limit := (uint64(1) << 32) / uint64(n) * uint64(n)
	var buf [4]byte
	for {
		// crypto/rand.Read never returns an error (it aborts the program if the
		// system's randomness source fails).
		_, _ = rand.Read(buf[:])
		if v := uint64(binary.BigEndian.Uint32(buf[:])); v < limit {
			return int(v % uint64(n))
		}
	}
}
