package schema

import (
	"math/bits"
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"
	"time"

	utilstrings "github.com/gofiber/utils/v2/strings"
)

// foldIndex finds a key in any case, and no other.
func TestFoldIndex(t *testing.T) {
	t.Parallel()

	const letters = "abcxyzABCXYZ019_-.@`[{\x80\xe9"
	r := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // G404 - test data
	random := func(n int) string {
		b := make([]byte, n)
		for i := range b {
			b[i] = letters[r.IntN(len(letters))]
		}
		return string(b)
	}
	for _, count := range []int{0, 1, 2, 5, 16, 17, 100, 600} {
		for range 20 {
			paths, places, longest := []directPath(nil), map[string]int32{}, 3+r.IntN(90)
			for len(paths) < count {
				key := random(1 + r.IntN(longest))
				if _, ok := places[utilstrings.ToLower(key)]; !ok {
					places[utilstrings.ToLower(key)] = int32(len(paths)) //nolint:gosec // G115 - at most 600
					paths = append(paths, directPath{key: key})
				}
			}
			x := newFoldIndex(paths)
			keys := []string{""}
			for _, path := range paths {
				near := []byte(path.key)
				near[r.IntN(len(near))] ^= 1 << r.IntN(8)
				keys = append(keys, path.key, utilstrings.ToLower(path.key), utilstrings.ToUpper(path.key), path.key+"a", path.key[1:], string(near), random(len(near)))
			}
			for _, key := range keys {
				want, ok := places[utilstrings.ToLower(key)]
				if !ok {
					want = -1
				}
				if got := x.lookup(paths, key); got != want {
					t.Fatalf("%d keys: %q is found at %d, want %d", count, key, got, want)
				}
			}
		}
	}
}

// What a request takes grows with its length, not with the square of that, however it is made to
// take long.
func TestLongRequestsTakeLinearTime(t *testing.T) {
	t.Parallel()

	type form struct {
		A, B, C, D []string
		M          map[string]string
	}
	d := NewDecoder()
	take := func(name string, keys []string) form {
		var got form
		decode := func(dst *form, keys []string) time.Duration {
			start := time.Now()
			_ = d.DecodeValues(dst, keys, keys) //nolint:errcheck // some are refused
			return time.Since(start)
		}
		// On a slow or busy machine, fewer pairs take their time as well, and any of the calls can be held up.
		many := decode(&got, keys)
		for try := 0; many > time.Second; try++ {
			few := decode(new(form), keys[:len(keys)/64])
			if many <= 8*64*few {
				break
			}
			if try == 2 {
				t.Errorf("%s: took %v, and %v for a 64th of the pairs", name, many, few)
				break
			}
			many = min(many, decode(new(form), keys))
		}
		return got
	}
	keys := make([]string, 200_000)
	for name, key := range map[string]func(i int) string{
		"alternating":            func(i int) string { return "ab"[i&1:][:1] },
		"back and forth":         func(i int) string { return "abba"[i&3:][:1] },
		"many of each in a row":  func(i int) string { return "abcd"[i/10&3:][:1] },
		"longer and longer runs": func(i int) string { return "ab"[bits.Len(uint(i))&1:][:1] },
		"no order":               func(i int) string { return "abcd"[uint32(i)*2654435769>>30:][:1] },
		"others between":         func(i int) string { return []string{"a", "m." + strconv.Itoa(i&0xfff)}[i&1] },
	} {
		for i := range keys {
			keys[i] = key(i)
		}
		if got := take(name, keys); len(got.A) == 0 || slices.ContainsFunc(got.A, func(value string) bool { return value != "a" }) {
			t.Errorf("%s: got %d values for a", name, len(got.A))
		}
	}
}
