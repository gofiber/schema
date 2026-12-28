package schema

import (
	"math/bits"
	"math/rand/v2"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	utilstrings "github.com/gofiber/utils/v2/strings"
)

// foldIndex finds a key in any case, and no other. So does the shortcut that resolve takes.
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
				// resolveRun finds the same, or leaves the key to lookup.
				info, slots := structMeta{direct: paths, directIndex: x}, []int32{0}
				if n := info.resolveRun([]string{key}, slots, new(resolution), 0); n == 1 && slots[0] != want {
					t.Fatalf("%d keys: %q resolves to %d, want %d", count, key, slots[0], want)
				}
			}
		}
	}
}

// The path that is just a field's name is found from the field, unless its name leads to another
// field, or the field is of other metadata.
func TestOwnPath(t *testing.T) {
	t.Parallel()

	d, other := sharingDecoder(&metaStore{max: 100}), sharingDecoder(&metaStore{max: 100})
	for _, typ := range []reflect.Type{reflect.TypeFor[listItem](), reflect.TypeFor[chainForm](), reflect.TypeFor[checkedLine](), reflect.TypeFor[twinsForm]()} {
		info, own := d.cache.get(typ), map[*fieldInfo]*directPath{}
		for i := range info.direct {
			if p := &info.direct[i]; len(p.part.hops) == 1 {
				own[p.part.field] = p
			}
		}
		for _, f := range info.fields {
			if got := info.ownPath(f); got != own[f] || other.cache.get(typ).ownPath(f) != nil {
				t.Errorf("%v: field %s has the path %+v, want %+v, and none in other metadata", typ, f.alias, got, own[f])
			}
		}
	}
}

// The pairs of a form are grouped by key only if a key comes again apart from the pair before it,
// however long the form is. Values that follow each other do not need it, nor do keys that differ.
func TestGroupedOnlyIfKeysRepeat(t *testing.T) {
	t.Parallel()

	d := NewDecoder()
	info := d.cache.get(reflect.TypeFor[roomForm]()).structMeta
	resolve := func(keys []string) (slots []int32, apart bool) {
		slots = make([]int32, len(keys))
		_, apart = d.cache.resolve(info, keys, slots)
		return slots, apart
	}
	r := rand.New(rand.NewPCG(5, 6)) //nolint:gosec // G404 - test data
	for _, n := range []int{4, maxScanPairs, maxScanPairs + 1, 64, 65, 500, 1024, 1025, 2049, maxFilterPairs, maxFilterPairs + 1} {
		// Of most keys, neither the start nor the end tells the index.
		keys := append([]string{"n"}, keysOfRows("rows.#.m rows.#.attrs.of_the_row sub.rows.0.links.2.rows.#.rows.0.whole.1", upTo(n/3+1)...)...)[:n]
		if _, apart := resolve(keys); apart != (n > maxFilterPairs) {
			t.Errorf("%d keys that differ: grouped is %v", n, apart)
		}
		for range 20 {
			first := r.IntN(n - 1)
			again := first + 1 + r.IntN(n-1-first)
			was := keys[again]
			keys[again] = keys[first]
			if slots, apart := resolve(keys); apart != (again > first+1 || n > maxFilterPairs) || !apart && slots[again] != keyAgain {
				t.Errorf("%d keys, place %d repeats place %d: grouped is %v", n, again, first, apart)
			}
			keys[again] = was
		}
		copy(keys[n-3:], slices.Repeat(keys[n-4:n-3], 3))
		if slots, apart := resolve(keys); n <= maxFilterPairs && (apart || !slices.Equal(slots[n-3:], []int32{keyAgain, keyAgain, keyAgain})) {
			t.Errorf("%d keys, the last four the same: grouped is %v, slots %v", n, apart, slots[n-3:])
		}
	}

	// A client can choose keys that differ but look repeated to the filter. Each of them is
	// compared with all those before, but only a few are: then the form is grouped.
	var keys []string
	for i, alike := 0, 0; alike <= maxRepeatScans; i++ {
		all := append(slices.Clone(keys), "attrs."+strconv.Itoa(i))
		slots, seen := slices.Repeat([]int32{keyParsed}, len(all)), make([]uint64, 16)
		at := firstAlike(all, slots, seen, 0)
		for at < len(keys) {
			at = firstAlike(all, slots, seen, at+1)
		}
		if at == len(keys) {
			alike++
		} else if len(keys) >= 40 {
			continue
		}
		if keys = all; len(keys) <= maxScanPairs {
			continue
		}
		if _, apart := resolve(keys); apart != (alike > maxRepeatScans) || len(keys) > 64 {
			t.Fatalf("%d keys, of which %d look repeated: grouped is %v", len(keys), alike, apart)
		}
	}
}

// What a request takes grows with its length, not with the square of that, however it is made to
// take long.
func TestLongRequestsTakeLinearTime(t *testing.T) {
	t.Parallel()

	type big struct {
		N    int `schema:"n"`
		Rest [maxAllocBytes - 8]byte
	}
	type form struct {
		A, B, C, D []string
		M          map[string]string
		Spent      []big      `schema:"spent"` // one takes the budget
		Rows       []roomForm `schema:"rows"`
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

	// Each key of a list that no longer fits in the budget asks how long the list gets, and comes
	// upon the same last key. What that costs must not depend on how long the client made that.
	const long = 1 << 20
	for _, last := range []string{
		"rows.999." + strings.Repeat("x", long+1), // as long as a name, as far as foldIndex.lens tells
		"rows.999." + strings.Repeat("x.", long/2) + "n",
		"rows." + strings.Repeat("0", long) + ".n",
		"rows." + strings.Repeat("9", long) + ".n",
		strings.Repeat("rows.", long/5) + "n",
	} {
		keys := slices.Concat([]string{"spent.0.n"}, keysOfRows("rows.#.n rows.#.N rows.#.m rows.#.M", upTo(1000)...), []string{last})
		if got := take("a last key of "+last[:12], keys); got.Rows != nil {
			t.Errorf("last key %.12q: got %d rows past the budget", last, len(got.Rows))
		}
	}
}

// A part has no room for an offset past 4 GiB. A list that lies so far behind a pointer is
// reached field by field.
func TestFarListPastTheLargestOffset(t *testing.T) {
	t.Parallel()
	if strconv.IntSize < 64 {
		t.Skip("no type is that large")
	}
	type near struct{ Rows []struct{ V int } }
	rows := NewDecoder().cache.get(reflect.TypeFor[near]()).fields[0]
	for size, far := range map[int]bool{8: true, 1 << (strconv.IntSize / 2): false} {
		big := reflect.StructOf([]reflect.StructField{
			{Name: "Pad", Type: reflect.ArrayOf(size, reflect.TypeFor[byte]())}, {Name: "Rows", Type: rows.typ},
		})
		form := reflect.StructOf([]reflect.StructField{{Name: "P", Type: reflect.PointerTo(big)}})
		p := pathPart{field: rows, hops: []pathHop{{index: []int{0}}, {index: []int{1}}}}
		if got := p.goFar(form, nil) != nil; got != far {
			t.Errorf("%d bytes into the struct: the list is reached by its offset: %v, want %v", size, got, far)
		}
	}
}
