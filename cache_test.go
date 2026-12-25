package schema

import (
	"fmt"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"unsafe"

	utils "github.com/gofiber/utils/v2"
	utilstrings "github.com/gofiber/utils/v2/strings"
)

func TestNextPathSegment(t *testing.T) {
	cases := []struct {
		path    string
		start   int
		end     int
		segment string
		wantErr bool
	}{
		{"a.b", 0, 1, "a", false},
		{"a.b", 2, 3, "b", false},
		{"abc.defgh", 0, 3, "abc", false},
		// dot exactly on the SWAR word boundary
		{"abcdefgh.x", 0, 8, "abcdefgh", false},
		// segments longer than one SWAR word
		{"averylongsegmentname.next", 0, 20, "averylongsegmentname", false},
		{"averylongsegmentname.next", 21, 25, "next", false},
		{"noseparatorhere", 0, 15, "noseparatorhere", false},
		// non-ASCII bytes must pass through the word scan untouched
		{"héllo.wörld", 0, 6, "héllo", false},
		{"", 0, 0, "", true},
		{".abc", 0, 0, "", true},
		{"a..b", 2, 0, "", true},
	}
	for _, c := range cases {
		end, segment, err := nextPathSegment(c.path, c.start)
		if c.wantErr {
			if err == nil {
				t.Errorf("nextPathSegment(%q, %d): expected error", c.path, c.start)
			}
			continue
		}
		if err != nil {
			t.Errorf("nextPathSegment(%q, %d): unexpected error %v", c.path, c.start, err)
			continue
		}
		if end != c.end || segment != c.segment {
			t.Errorf("nextPathSegment(%q, %d) = (%d, %q), want (%d, %q)",
				c.path, c.start, end, segment, c.end, c.segment)
		}
	}
}

func BenchmarkNextPathSegment(b *testing.B) {
	const path = "averylongsegmentname.middle.tail"
	for b.Loop() {
		for start := 0; ; {
			end, _, err := nextPathSegment(path, start)
			if err != nil || end == len(path) {
				break
			}
			start = end + 1
		}
	}
}

// The setDefaults fast path must not be defeated by anonymous pointers the
// walk can never allocate (unexported ones).
func TestNeedsDefaultsWalk(t *testing.T) {
	type hidden struct {
		X string `schema:"x"`
	}
	type onlyUnexported struct {
		*hidden
		A string `schema:"a"`
	}

	d := NewDecoder()
	if d.cache.get(reflect.TypeFor[onlyUnexported]()).needsDefaultsWalk {
		t.Error("unexported anonymous pointer must not force the defaults walk")
	}

	type Inner struct {
		Y string `schema:"y"`
	}
	type withExported struct {
		*Inner
		A string `schema:"a"`
	}
	if !d.cache.get(reflect.TypeFor[withExported]()).needsDefaultsWalk {
		t.Error("exported anonymous pointer must keep the defaults walk (it allocates)")
	}

	type withDefaults struct {
		A string `schema:"a,default:z"`
	}
	if !d.cache.get(reflect.TypeFor[withDefaults]()).needsDefaultsWalk {
		t.Error("default tags must keep the defaults walk")
	}
}

func BenchmarkParsePathCacheMiss(b *testing.B) {
	type Nested struct {
		Value string `schema:"value"`
	}
	type Outer struct {
		Items []Nested `schema:"items"`
	}
	d := NewDecoder()
	typ := reflect.TypeFor[Outer]()
	b.ReportAllocs()
	info := d.cache.get(typ)
	for b.Loop() {
		info.paths.clear()
		if _, err := d.cache.parsePath("items.0.value", typ); err != nil {
			b.Fatal(err)
		}
	}
}

// foldASCIILower backs the allocation-free case-insensitive probes. It has to
// agree with the utils folder it stands in for at every length, and leave
// non-ASCII bytes untouched.
func TestFoldASCIILower(t *testing.T) {
	t.Parallel()

	alphabet := make([]byte, 0, 256)
	for c := range 256 {
		alphabet = append(alphabet, byte(c))
	}

	for n := 0; n <= maxDirectKeyLen; n++ {
		for off := range 256 {
			in := make([]byte, n)
			for i := range in {
				in[i] = alphabet[(off+i*7)%256]
			}
			src := string(in)
			var buf [maxDirectKeyLen]byte
			changed := foldASCIILower(buf[:], src)
			got := string(buf[:n])
			want := utilstrings.ToLower(src)
			if got != want {
				t.Fatalf("foldASCIILower(%q) = %q, want %q", src, got, want)
			}
			if changed != (got != src) {
				t.Fatalf("foldASCIILower(%q) reported changed=%v, want %v", src, changed, got != src)
			}
		}
	}
}

// A mixed-case path the direct map cannot answer goes through the generic
// parser, which folds every segment before its field lookup. That must not
// allocate.
func BenchmarkParsePathCacheMissMixedCase(b *testing.B) {
	type Nested struct {
		Value string `schema:"value"`
	}
	type Outer struct {
		Items []Nested `schema:"items"`
	}
	d := NewDecoder()
	typ := reflect.TypeFor[Outer]()
	b.ReportAllocs()
	info := d.cache.get(typ)
	for b.Loop() {
		info.paths.clear()
		if _, err := d.cache.parsePath("Items.0.Value", typ); err != nil {
			b.Fatal(err)
		}
	}
}

// parsePathInfo rejects a dotless key that misses the direct map without
// parsing it. That is only sound if the map holds every field a bare alias can
// reach, so a single-segment path must parse exactly when the map holds its
// folded form.
func TestDirectMapCoversEveryBareAlias(t *testing.T) {
	t.Parallel()

	type Leaf struct {
		Value string `schema:"value"`
	}
	type Embedded struct {
		Promoted string `schema:"promoted"`
	}
	type Dup struct {
		A string `schema:"same"`
		B string `schema:"same"`
	}
	// A named map type is still a map field, decoded entry by entry.
	type Attrs map[string]string
	type Shapes struct {
		Embedded
		Dup
		Plain      string     `schema:"plain"`
		MixedCase  string     `schema:"MixedCase"`
		Nested     Leaf       `schema:"nested"`
		NestedPtr  *Leaf      `schema:"nestedptr"`
		Items      []Leaf     `schema:"items"`
		Scalars    []int      `schema:"scalars"`
		Skipped    string     `schema:"-"`
		Unexported string     `schema:"unexported"`
		Dotted     string     `schema:"dot.ted"`
		Deep       [][]string `schema:"deep"`
		Attrs      Attrs      `schema:"attrs"`
	}

	types := []reflect.Type{
		reflect.TypeFor[Leaf](), reflect.TypeFor[Dup](),
		reflect.TypeFor[Embedded](), reflect.TypeFor[Shapes](),
	}
	// Every alias above, some case variants, and keys that only resemble one.
	keys := []string{
		"value", "same", "promoted", "plain", "mixedcase", "MixedCase", "MIXEDCASE",
		"nested", "nestedptr", "items", "scalars", "skipped", "-", "unexported",
		"dot.ted", "dotted", "deep", "embedded", "dup", "missing", "", "plainx", "Plain",
		"attrs", "ATTRS",
	}

	d := NewDecoder()
	for _, typ := range types {
		info := d.cache.get(typ)
		for _, key := range keys {
			if strings.IndexByte(key, '.') >= 0 {
				continue // the shortcut only claims anything about dotless keys
			}
			_, err := d.cache.parsePath(key, typ)
			inDirect := info.directIndex.lookup(info.direct, key) >= 0
			if (err == nil) != inDirect {
				t.Fatalf("%s: parsePath(%q) err=%v but direct path=%v", typ, key, err, inDirect)
			}
		}
	}
}

// fromTextArray is a slice element of a sort whose list no struct keeps, so that each key
// for one is parsed.
type fromTextArray [1]struct{ V string }

func (f *fromTextArray) UnmarshalText(text []byte) error {
	f[0].V = "text " + string(text)
	return nil
}

// The path cache seals and spills under concurrent writers. Every path must
// still resolve to its own index, whichever side of the seal it landed on.
func TestPathCacheConcurrentSpill(t *testing.T) {
	type S struct {
		Items []fromTextArray `schema:"items"` // each named whole, by a path of its own
	}
	const goroutines, per = 8, maxFastPaths/2 + 64 // together well past the seal

	d := NewDecoder()
	var wg sync.WaitGroup
	errs := make(chan error, goroutines)
	for g := range goroutines {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := range per {
				idx := (g*per + i) % (maxFastPaths + 128) // overlap between goroutines
				key := "items." + strconv.Itoa(idx)
				var s S
				if err := d.Decode(&s, map[string][]string{key: {key}}); err != nil {
					errs <- err
					return
				}
				if len(s.Items) != idx+1 || s.Items[idx][0].V != "text "+key {
					errs <- fmt.Errorf("%s decoded into %d items, [%d]=%q", key, len(s.Items), idx, s.Items[idx][0].V)
					return
				}
			}
		}(g)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	info := d.cache.get(reflect.TypeFor[S]())
	if !info.paths.sealed.Load() {
		t.Fatal("expected the cache to have sealed")
	}
}

// Decode callers (e.g. Fiber binders) pass map keys that alias reused request
// buffers. pathCache must clone the key so later buffer reuse cannot poison it.
func TestParsePathDetachesCacheKey(t *testing.T) {
	// Use a slice-index path, as statically resolvable keys are served from the
	// direct map and never stored in the path cache.
	type Item struct {
		Value string `schema:"value"`
	}
	type S struct {
		Items []Item `schema:"items"`
	}
	d := NewDecoder()
	buf := []byte("items.0.value")
	var s S
	if err := d.Decode(&s, map[string][]string{utils.UnsafeString(buf): {"x"}}); err != nil {
		t.Fatal(err)
	}
	copy(buf, "xtems.9.qalue") // simulate fasthttp buffer reuse mutating the key bytes

	keys := cachedPathKeys(&d.cache.get(reflect.TypeOf(s)).paths)
	if len(keys) != 1 {
		t.Fatalf("expected 1 cached path, got %d (%v)", len(keys), keys)
	}
	if keys[0] != "items.0.value" {
		t.Fatalf("path cache key mutated to %q; key must be cloned before caching", keys[0])
	}
}

// Map keys are chosen by the client, so a path through a map field must not be
// cached with them. Otherwise every distinct key ever sent would stay in the
// cache. What precedes the key is cached once for each map.
func TestMapKeysAreNotCached(t *testing.T) {
	t.Parallel()

	type Item struct {
		Name  string            `schema:"name"`
		Attrs map[string]string `schema:"attrs"`
	}
	type S struct {
		Attrs  map[string]string `schema:"attrs"`
		Nested struct {
			Attrs map[string]int `schema:"attrs"`
		} `schema:"nested"`
		Items []Item `schema:"items"`
	}

	d := NewDecoder()
	var s S
	// The first path through a slice of structs is cached, as before.
	if err := d.Decode(&s, map[string][]string{"items.0.name": {"x"}}); err != nil {
		t.Fatal(err)
	}
	paths := &d.cache.get(reflect.TypeOf(s)).paths
	before := len(cachedPathKeys(paths))
	if before != 1 {
		t.Fatalf("expected the slice path to be cached, got %d entries", before)
	}

	const n = 2 * maxFastPaths
	for i := range n {
		key := strconv.Itoa(i)
		src := map[string][]string{
			"attrs." + key:         {"v"},
			"nested.attrs." + key:  {"1"},
			"items.0.attrs." + key: {"v"},
		}
		if err := d.Decode(&s, src); err != nil {
			t.Fatal(err)
		}
	}

	keys := cachedPathKeys(paths)
	slices.Sort(keys)
	if want := []string{"items.0.name", "nested.attrs."}; !slices.Equal(keys, want) {
		t.Fatalf("after %d distinct map keys the path cache holds %q, want %q", n, keys, want)
	}
	if len(s.Attrs) != n || len(s.Nested.Attrs) != n || len(s.Items[0].Attrs) != n {
		t.Fatalf("got %d, %d and %d entries, want %d each", len(s.Attrs), len(s.Nested.Attrs), len(s.Items[0].Attrs), n)
	}
}

// cachedPathKeys lists everything the cache holds, published map and spill.
func cachedPathKeys(c *pathCache) []string {
	var keys []string
	if m := c.fast.Load(); m != nil {
		for k := range *m {
			keys = append(keys, k)
		}
	}
	c.spill.Range(func(k, _ any) bool {
		keys = append(keys, k.(string))
		return true
	})
	return keys
}

// Past maxFastPaths the cache spills instead of growing the map it copies on
// every write, but every path must still be cached and served.
func TestPathCacheSpill(t *testing.T) {
	t.Parallel()

	type Item struct {
		Value string `schema:"value"`
	}
	type S struct {
		Items []Item `schema:"items"`
	}
	d := NewDecoder()
	typ := reflect.TypeFor[S]()
	info := d.cache.get(typ)

	const n = maxFastPaths + 64
	want := make([]string, 0, n)
	for i := range n {
		want = append(want, "items."+strconv.Itoa(i)+".value")
	}
	for _, p := range want {
		if _, err := d.cache.parsePath(p, typ); err != nil {
			t.Fatalf("parsePath(%q): %v", p, err)
		}
	}
	if !info.paths.sealed.Load() {
		t.Fatal("cache should be sealed past maxFastPaths")
	}
	if got := len(*info.paths.fast.Load()); got != maxFastPaths {
		t.Fatalf("published map holds %d paths, want %d", got, maxFastPaths)
	}
	// Every path, spilled or not, still resolves to the right index.
	for i, p := range want {
		parts, ok := info.paths.load(p)
		if !ok {
			t.Fatalf("path %q not cached", p)
		}
		if parts[0].index != i {
			t.Fatalf("path %q cached as index %d, want %d", p, parts[0].index, i)
		}
	}
	if got := len(cachedPathKeys(&info.paths)); got != n {
		t.Fatalf("cache holds %d paths, want %d", got, n)
	}

	info.paths.clear()
	if info.paths.sealed.Load() || info.paths.fast.Load() != nil {
		t.Fatal("clear must reset the cache")
	}
	if got := len(cachedPathKeys(&info.paths)); got != 0 {
		t.Fatalf("cache holds %d paths after clear, want 0", got)
	}
}

// The parser sizes its hop and part slices from a key's separator count, which
// nothing has validated yet. A key that is mostly separators is rejected at its
// first segment, so it must not first reserve in proportion to its length.
func TestParserReservationDoesNotScaleWithSeparators(t *testing.T) {
	c := newCache()
	// The key starts with the name of a slice of structs, because a key that starts
	// like no name that leads on is turned away without the parser.
	typ := reflect.TypeOf(struct {
		A string
		B []struct{ C string }
	}{})

	const iters = 100
	allocated := func(dots int) uint64 {
		key := "b" + strings.Repeat(".", dots)
		if _, err := c.parsePath(key, typ); err == nil {
			t.Fatalf("parsePath(%d separators) succeeded, want rejection", dots)
		}
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		for range iters {
			_, _ = c.parsePath(key, typ)
		}
		runtime.ReadMemStats(&after)
		return after.TotalAlloc - before.TotalAlloc
	}

	short := allocated(maxPathReserve)
	long := allocated(maxPathReserve * 512)
	if short == 0 || long > short*4 {
		t.Fatalf("%d separators allocate %d bytes over %d rejections against %d for %d separators: the reservation follows the key length",
			maxPathReserve*512, long, iters, short, maxPathReserve)
	}
}

// slotTypes returns n distinct struct types, more than the type cache has
// slots when n > typeCacheSlots, so that some must share one.
func slotTypes(n int) []reflect.Type {
	types := make([]reflect.Type, n)
	for i := range types {
		types[i] = reflect.StructOf([]reflect.StructField{{
			Name: "F" + strconv.Itoa(i),
			Type: reflect.TypeFor[string](),
		}})
	}
	return types
}

// The slots in front of the type cache hand every type its own metadata,
// however many types share a slot. A type takes the first of its two slots that
// no other type's live entry holds, so it is in neither only when other types
// hold both. A slot stays with the entry that took it and does not change hands
// on every call.
func TestTypeCacheSlotsShared(t *testing.T) {
	t.Parallel()

	c := newCache()
	types := slotTypes(3 * typeCacheSlots)
	infos := make([]*structInfo, len(types))
	for i, typ := range types {
		infos[i] = c.get(typ)
	}
	var held [typeCacheSlots]*cacheEntry
	for i := range held {
		held[i] = c.slots[i].Load()
	}
	for range 2 {
		for i, typ := range types {
			if c.get(typ) != infos[i] {
				t.Fatalf("type %d: got different metadata on a repeat call", i)
			}
		}
	}
	second := 0
	for i, typ := range types {
		if f := infos[i].fields; len(f) != 1 || f[0].name != "F"+strconv.Itoa(i) {
			t.Fatalf("type %d: got the metadata of another type", i)
		}
		i1, i2 := typeSlot(typ), typeSlot2(typ)
		switch e1, e2 := c.slots[i1].Load(), c.slots[i2].Load(); {
		case e1 != nil && e1.typ == typ:
		case e2 != nil && e2.typ == typ:
			second++
		case e1 == nil || e2 == nil:
			t.Fatalf("type %d: in neither of its slots, %d and %d, though one is free", i, i1, i2)
		}
	}
	for i := range held {
		e := c.slots[i].Load()
		if e != held[i] {
			t.Fatalf("slot %d changed hands on a repeat call", i)
		}
		if e == nil {
			continue
		}
		if i1, i2 := typeSlot(e.typ), typeSlot2(e.typ); uintptr(i) != i1 && uintptr(i) != i2 {
			t.Fatalf("slot %d holds a type whose slots are %d and %d", i, i1, i2)
		}
		if e.addr != typeAddr(e.typ) {
			t.Fatalf("slot %d holds an entry that does not carry its type's address, which lookups compare", i)
		}
	}
	if second == 0 {
		t.Fatal("no type took its second slot")
	}
}

// typeSlot2 returns the second cache.slots index t may take.
func typeSlot2(t reflect.Type) uintptr {
	return addrSlot2(typeAddr(t))
}

// slotPair returns two struct types that share a first slot, the second of
// which has a second slot of its own.
func slotPair(t *testing.T) (a, b reflect.Type) {
	t.Helper()
	types := slotTypes(16 * typeCacheSlots)
	for j, b := range types {
		if b1, b2 := typeSlot(b), typeSlot2(b); b1 != b2 {
			for _, a := range types[:j] {
				if typeSlot(a) == b1 {
					return a, b
				}
			}
		}
	}
	t.Fatal("no two types share a first slot")
	return nil, nil
}

// A type whose first slot another type holds takes its second, in the type
// cache and in the encoder's plans alike. Neither type then looks itself up in
// the map on every call.
func TestTypeCacheSecondSlot(t *testing.T) {
	t.Parallel()

	a, b := slotPair(t)
	a1, b2 := typeSlot(a), typeSlot2(b)
	c := newCache()
	c.get(a)
	c.get(b)
	if e := c.slots[a1].Load(); e == nil || e.typ != a {
		t.Errorf("the first type is not in its first slot, %d", a1)
	}
	if e := c.slots[b2].Load(); e == nil || e.typ != b {
		t.Errorf("the second type is not in its second slot, %d", b2)
	}
	enc := NewEncoder()
	enc.structInfo(a)
	enc.structInfo(b)
	if p := enc.encSlots[a1].Load(); p == nil || p.typ != a {
		t.Errorf("the first type's plan is not in its first slot, %d", a1)
	}
	if p := enc.encSlots[b2].Load(); p == nil || p.typ != b {
		t.Errorf("the second type's plan is not in its second slot, %d", b2)
	}
}

// A claim that loses the race for its type's first slot leaves what the winner
// stored, and leaves the second slot free. A type racing itself takes one slot.
func TestTypeCacheClaimLosingRace(t *testing.T) {
	t.Parallel()

	typ := slotTypes(1)[0]
	var slot, slot2 atomic.Pointer[cacheEntry]
	winner := &cacheEntry{typ: typ, gen: 1}
	slot.Store(winner)
	claimSlot(&slot, nil, &slot2, nil, &cacheEntry{typ: typ, gen: 1})
	if slot.Load() != winner || slot2.Load() != nil {
		t.Errorf("the losing claim took a slot")
	}
	var plan, plan2 atomic.Pointer[encPlan]
	won := &encPlan{typ: typ, gen: 1}
	plan.Store(won)
	claimPlanSlot(&plan, nil, &plan2, nil, &encPlan{typ: typ, gen: 1})
	if plan.Load() != won || plan2.Load() != nil {
		t.Errorf("the losing plan claim took a slot")
	}
}

// A build that loses the race to store its type's metadata gets what the winner
// stored. The calls of one generation then share a structInfo, and the
// fieldInfos that cached paths hold stay the ones later parses find. An entry
// left from an older configuration gives way to the current one, and never the
// other way around.
func TestTypeCachePublishLosingRace(t *testing.T) {
	t.Parallel()

	c := newCache()
	typ := slotTypes(1)[0]
	winner := &cacheEntry{typ: typ, gen: c.gen.Load()}
	if c.publish(winner) != winner {
		t.Fatal("the first build was not published")
	}
	if c.publish(&cacheEntry{typ: typ, gen: winner.gen}) != winner {
		t.Error("the losing build was published")
	}
	next := &cacheEntry{typ: typ, gen: winner.gen + 1}
	if c.publish(next) != next {
		t.Error("the stale entry was kept")
	}
	if c.publish(winner) != next {
		t.Error("a stale build replaced the current entry")
	}
	if v, _ := c.m.Load(typ); v != next {
		t.Error("the current entry is not the one stored")
	}
}

// First lookups of a type that race each other all return one structInfo.
func TestTypeCacheRacingBuilds(t *testing.T) {
	typ := slotTypes(1)[0]
	for range 2000 {
		c := newCache()
		var infos [8]*structInfo
		var wg sync.WaitGroup
		start := make(chan struct{})
		for g := range infos {
			wg.Go(func() {
				<-start
				infos[g] = c.get(typ)
			})
		}
		close(start)
		wg.Wait()
		for _, info := range infos {
			if info != infos[0] {
				t.Fatal("racing builds returned two structInfos of one type")
			}
		}
	}
}

// Types at a regular stride spread over the slots by their second index. The
// linker lays types out that way, and reflect allocates the ones it makes at
// run time that way too. The second index matters most where the address's bits
// give the types few first ones, a single one at strides of 512 bytes and more.
// There, 64 types reach at least 20 of the 32 slots, where types at random
// addresses reach 27 on average.
func TestTypeSlotsSpreadStrides(t *testing.T) {
	t.Parallel()

	for _, stride := range []uintptr{16, 32, 48, 64, 96, 112, 128, 256, 512, 4096} {
		var seen [typeCacheSlots]bool
		n := 0
		for k := range uintptr(2 * typeCacheSlots) {
			if i := addrSlot2(0x1000_0000 + k*stride); !seen[i] {
				seen[i] = true
				n++
			}
		}
		if n < 20 {
			t.Errorf("stride %d: 64 types reach %d slots as second indices, want at least 20", stride, n)
		}
	}
}

// A reconfiguration empties the cache and its slots, and an entry left from an
// older configuration gives its slot up to the current one.
func TestTypeCacheSlotsReset(t *testing.T) {
	t.Parallel()

	c := newCache()
	typ := slotTypes(1)[0]
	before := c.get(typ)

	c.l.Lock()
	c.reset()
	c.l.Unlock()
	for typ := range c.m.Range {
		t.Fatalf("%v survived the reset", typ)
	}
	for i := range c.slots {
		if c.slots[i].Load() != nil {
			t.Fatalf("slot %d survived the reset", i)
		}
	}
	after := c.get(typ)
	if after == before {
		t.Fatal("got the metadata built before the reset")
	}

	// An entry a build racing the reset stored after it.
	slot := &c.slots[typeSlot(typ)]
	slot.Store(&cacheEntry{info: before, typ: typ, addr: typeAddr(typ), gen: c.gen.Load() - 1})
	if c.get(typ) != after {
		t.Fatal("got the metadata of a stale slot entry")
	}
	if e := slot.Load(); e == nil || e.info != after || e.gen != c.gen.Load() {
		t.Fatal("the stale slot entry was not replaced")
	}
}

// Concurrent lookups of types sharing slots, interleaved with
// reconfigurations, always return metadata of the type asked for.
func TestTypeCacheSlotsConcurrent(t *testing.T) {
	t.Parallel()

	c := newCache()
	types := slotTypes(2 * typeCacheSlots)
	var wg sync.WaitGroup
	for g := range 4 {
		wg.Go(func() {
			for n := range 200 {
				i := (g*7 + n) % len(types)
				if f := c.get(types[i]).fields; len(f) != 1 || f[0].name != "F"+strconv.Itoa(i) {
					t.Errorf("type %d: got the metadata of another type", i)
					return
				}
			}
		})
	}
	wg.Go(func() {
		for range 20 {
			c.l.Lock()
			c.reset()
			c.l.Unlock()
		}
	})
	wg.Wait()
}

func caseMask(s string, mask int) string {
	b := []byte(s)
	for i := range b {
		if mask&(1<<i) != 0 && b[i] >= 'a' && b[i] <= 'z' {
			b[i] -= 'a' - 'A'
		}
	}
	return string(b)
}

// "ITEMS.0001.value" is "items.1.value". The client can spell one path many
// ways, but only the spelling the struct declares and its lower case are kept.
func TestPathCacheIsBoundedBySpellings(t *testing.T) {
	t.Parallel()

	type Item struct {
		Value string `schema:"value"`
	}
	type S struct {
		Items []Item `schema:"items"`
	}
	d := NewDecoder()
	info := d.cache.get(reflect.TypeFor[S]())

	const pads, masks = 200, 128
	if pads*masks <= maxFastPaths+maxSpillPaths {
		t.Fatal("the test sends fewer spellings than the cache holds")
	}
	for pad := range pads {
		for mask := range masks {
			key := caseMask("items", mask) + "." + strings.Repeat("0", pad) + "1." + caseMask("value", mask>>5)
			var s S
			if err := d.Decode(&s, map[string][]string{key: {"x"}}); err != nil {
				t.Fatalf("%q: %v", key, err)
			}
			if len(s.Items) != 2 || s.Items[1].Value != "x" {
				t.Fatalf("%q decoded to %+v", key, s.Items)
			}
		}
	}
	if keys := cachedPathKeys(&info.paths); len(keys) != 1 || keys[0] != "items.1.value" {
		t.Fatalf("cache holds %q, want only the declared spelling", keys)
	}
	if info.paths.full() {
		t.Fatal("one path filled the cache")
	}
}

// The cache keeps the canonical spellings of a path. Others decode, but are
// parsed each time.
func TestPathCacheKeepsCanonicalSpellings(t *testing.T) {
	t.Parallel()

	type Item struct {
		Value string `schema:"Value"`
	}
	type S struct {
		Items []Item `schema:"Items"`
	}
	d := NewDecoder()
	info := d.cache.get(reflect.TypeFor[S]())
	// Decode asks the parser only for the first key of a list, see keepList.
	parse := func(key string) {
		if _, err := d.cache.parseIndirect(key, info, 0); err != nil {
			t.Fatalf("%q: %v", key, err)
		}
	}

	for _, tc := range []struct {
		key  string
		kept bool
	}{
		{"Items.1.Value", true},
		{"items.1.value", true},
		{"Items.1.value", true},
		{"items.10.Value", true},
		{"ITEMS.1.Value", false},
		{"Items.1.VALUE", false},
		{"iTems.1.Value", false},
		{"Items.01.Value", false},
		{"Items.+1.Value", false},
		{"Items.00.Value", false},
		{"Items.-0.Value", false},
	} {
		var s S
		if err := d.Decode(&s, map[string][]string{tc.key: {"x"}}); err != nil {
			t.Fatalf("%q: %v", tc.key, err)
		}
		if n := len(s.Items); n == 0 || s.Items[n-1].Value != "x" {
			t.Fatalf("%q decoded to %+v", tc.key, s.Items)
		}
		parse(tc.key)
		if _, kept := info.paths.load(tc.key); kept != tc.kept {
			t.Errorf("%q kept = %v, want %v", tc.key, kept, tc.kept)
		}
	}
	for _, tc := range []struct {
		key  string
		kept bool
	}{{"items.0.value", true}, {"items.00.value", false}} {
		var s S
		if err := d.Decode(&s, map[string][]string{tc.key: {"x"}}); err != nil {
			t.Fatalf("%q: %v", tc.key, err)
		}
		parse(tc.key)
		if _, kept := info.paths.load(tc.key); kept != tc.kept {
			t.Errorf("%q kept = %v, want %v", tc.key, kept, tc.kept)
		}
	}
}

// deepNode contains itself through a slice, so its paths have any depth.
type deepNode struct {
	A []deepNode `schema:"a"`
	V int        `schema:"vvvv"`
}

func deepPath(depth, index int) string {
	return strings.Repeat("a.0.", depth-1) + "a." + strconv.Itoa(index) + ".vvvv"
}

// A type that contains itself has paths of any depth. The entry caps alone
// would let a client pin a lot of parsed state, so the cache also stops at a
// total size.
func TestPathCacheIsBoundedByBytes(t *testing.T) {
	t.Parallel()

	d := NewDecoder()
	info := d.cache.get(reflect.TypeFor[deepNode]())

	const maxDepth = 60
	if n := len(deepPath(maxDepth, maxParserIndex)); n > maxCachedPathLen {
		t.Fatalf("test path is %d bytes, over the %d the cache keeps", n, maxCachedPathLen)
	}
	weight := func(depth int) int {
		arrays := 2 * (depth + 1) // append doubles the arrays, so they hold at most twice the segments
		return len(deepPath(depth, maxParserIndex)) + arrays*int(unsafe.Sizeof(pathPart{})) + arrays*int(unsafe.Sizeof(pathHop{}))
	}
	kept, sent := 0, 0
	for depth := maxDepth; depth >= 2 && !info.paths.full(); depth-- {
		for index := 0; index <= maxParserIndex && !info.paths.full(); index++ {
			key := deepPath(depth, index)
			var s deepNode
			if err := d.Decode(&s, map[string][]string{key: {"7"}}); err != nil {
				t.Fatalf("%q: %v", key, err)
			}
			n := &s
			for range depth - 1 {
				n = &n.A[0]
			}
			if len(n.A) != index+1 || n.A[index].V != 7 {
				t.Fatalf("%q decoded wrong", key)
			}
			sent++
			if _, ok := info.paths.load(key); ok {
				kept++
			}
		}
	}
	if !info.paths.full() {
		t.Fatalf("%d deep paths did not fill the cache", sent)
	}
	if kept != sent {
		t.Fatalf("kept %d of %d paths sent before the cache filled", kept, sent)
	}
	if got := info.paths.bytes.Load(); got < maxPathCacheBytes || got > maxPathCacheBytes+int64(weight(maxDepth)) {
		t.Fatalf("cache weighs %d bytes, want within one entry over %d", got, maxPathCacheBytes)
	}
	if kept >= maxFastPaths+maxSpillPaths/4 || kept < maxPathCacheBytes/weight(maxDepth) {
		t.Fatalf("cache kept %d deep paths, want between %d and %d", kept, maxPathCacheBytes/weight(maxDepth), maxFastPaths+maxSpillPaths/4)
	}
	// Past the bound a new path is decoded and not kept (two nonzero indexes: no fill key had them).
	for _, key := range []string{"a.1.a.1.vvvv", strings.Repeat("a.0.", maxDepth-2) + "a.1.a.1.vvvv"} {
		var s deepNode
		if err := d.Decode(&s, map[string][]string{key: {"7"}}); err != nil {
			t.Fatalf("%q after the cache filled: %v", key, err)
		}
		if _, ok := info.paths.load(key); ok {
			t.Fatalf("%q was kept by a full cache", key)
		}
	}
}

func TestPathCacheSkipsLongKeys(t *testing.T) {
	t.Parallel()

	d := NewDecoder()
	info := d.cache.get(reflect.TypeFor[deepNode]())

	// deepPath(depth, 0) is 4*depth+4 bytes; a wider last index takes the same depth past the limit.
	long := deepPath(maxCachedPathLen/4-1, maxParserIndex)
	if len(long) <= maxCachedPathLen {
		t.Fatalf("test key is %d bytes, want over %d", len(long), maxCachedPathLen)
	}
	var s deepNode
	if err := d.Decode(&s, map[string][]string{long: {"1"}}); err != nil {
		t.Fatal(err)
	}
	if keys := cachedPathKeys(&info.paths); len(keys) != 0 {
		t.Fatalf("cache kept %d paths of a key of %d bytes", len(keys), len(long))
	}

	exact := deepPath(maxCachedPathLen/4-1, 0)
	if len(exact) != maxCachedPathLen {
		t.Fatalf("test key is %d bytes, want %d", len(exact), maxCachedPathLen)
	}
	if err := d.Decode(&s, map[string][]string{exact: {"1"}}); err != nil {
		t.Fatal(err)
	}
	if keys := cachedPathKeys(&info.paths); len(keys) != 1 {
		t.Fatalf("cache holds %d paths, want the one at the limit", len(keys))
	}
}

// Clearing the cache lets it take paths again, spill included.
func TestPathCacheClearReopensSpill(t *testing.T) {
	t.Parallel()

	var c pathCache
	for i := range maxFastPaths + 8 {
		c.loadOrStore(strconv.Itoa(i), nil, 0)
	}
	if !c.sealed.Load() || c.spillLen.Load() != 8 {
		t.Fatalf("sealed=%v spillLen=%d, want sealed with 8 spilled", c.sealed.Load(), c.spillLen.Load())
	}
	c.clear()
	if c.sealed.Load() || c.spillLen.Load() != 0 || c.full() {
		t.Fatalf("clear left sealed=%v spillLen=%d full=%v", c.sealed.Load(), c.spillLen.Load(), c.full())
	}
}

func TestPathCacheSpillStopsAtCap(t *testing.T) {
	t.Parallel()

	var c pathCache
	for i := range maxFastPaths + maxSpillPaths {
		c.loadOrStore(strconv.Itoa(i), nil, 0)
	}
	if !c.full() {
		t.Fatalf("cache of %d spilled paths is not full", c.spillLen.Load())
	}
	if got := len(cachedPathKeys(&c)); got != maxFastPaths+maxSpillPaths {
		t.Fatalf("cache holds %d paths, want %d", got, maxFastPaths+maxSpillPaths)
	}
}

// The request chooses how many new paths one call brings, so keeping them must
// not copy the published map once per path. Filling the map would then copy
// half of maxFastPaths paths for each new one. On a decoder that has not seen
// the type, that is megabytes for a form of a few kilobytes.
func TestPathCacheFillDoesNotCopyPerPath(t *testing.T) {
	t.Parallel()

	var c pathCache
	var published *map[string][]pathPart
	copied := 0
	for i := range maxFastPaths {
		key := strconv.Itoa(i)
		c.loadOrStore(key, []pathPart{{index: i}}, 0)
		if m := c.fast.Load(); m != published {
			published = m
			copied += len(*m)
		}
		// Published or not yet, the path is served from here on.
		if parts, ok := c.load(key); !ok || parts[0].index != i {
			t.Fatalf("path %d is not cached", i)
		}
	}
	// A copy per path copies maxFastPaths/2 times the paths.
	if limit := 32 * maxFastPaths; copied > limit {
		t.Fatalf("%d new paths copied %d, more than %d: each path copies the map", maxFastPaths, copied, limit)
	}
	// The seal finds every path published, and spill left to the paths past it.
	if got, kept := len(*c.fast.Load()), len(cachedPathKeys(&c)); got != maxFastPaths || kept != maxFastPaths {
		t.Fatalf("full map holds %d of %d paths, want all %d published", got, kept, maxFastPaths)
	}
	c.loadOrStore("spilled", nil, 0)
	// A caller that looked a path up before it was published, and stores it
	// after the seal, is handed the published parts.
	if parts, loaded := c.loadOrStore("0", []pathPart{{index: -1}}, 0); !loaded || parts[0].index != 0 {
		t.Fatalf("storing a published path after the seal: loaded=%v parts=%v, want the published parts", loaded, parts)
	}
	if got := len(cachedPathKeys(&c)); !c.sealed.Load() || c.spillLen.Load() != 1 || got != maxFastPaths+1 {
		t.Fatalf("sealed=%v spillLen=%d with %d paths, want sealed with 1 spilled of %d", c.sealed.Load(), c.spillLen.Load(), got, maxFastPaths+1)
	}
}

// The same through Decode, where twice the new paths must cost about twice the
// bytes. Not parallel, as TotalAlloc counts the allocations of every running
// test.
func TestDecodeNewPathsAllocateLinearly(t *testing.T) {
	type Order struct {
		Lines []fromTextArray `schema:"lines"` // each named whole, by a path of its own
	}
	allocated := func(n int) uint64 {
		src := make(map[string][]string, n)
		for i := range n {
			src["lines."+strconv.Itoa(i)] = []string{"x"}
		}
		d := NewDecoder()
		info := d.cache.get(reflect.TypeFor[Order]())
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		var o Order
		if err := d.Decode(&o, src); err != nil {
			t.Fatal(err)
		}
		runtime.ReadMemStats(&after)
		if got := len(cachedPathKeys(&info.paths)); got != n {
			t.Fatalf("cache holds %d paths, want %d", got, n)
		}
		return after.TotalAlloc - before.TotalAlloc
	}
	half, all := allocated(maxFastPaths/2), allocated(maxFastPaths)
	if all > 3*half {
		t.Fatalf("%d new paths allocate %d bytes against %d for %d: each path copies the map", maxFastPaths, all, half, maxFastPaths/2)
	}
}

// Paths that wait for the copy that publishes them are cached once, whoever
// asks. They are published even if no new path brings the copy about, but only
// after they have answered the lookups that pay for it.
func TestPathCachePublishesWaitingPaths(t *testing.T) {
	t.Parallel()

	const n = 100
	var c pathCache
	fill := func() {
		for i := range n {
			c.loadOrStore(strconv.Itoa(i), []pathPart{{index: i}}, 1)
		}
	}
	fill()
	newest := strconv.Itoa(n - 1)
	if parts, loaded := c.loadOrStore(newest, []pathPart{{index: -1}}, 1); !loaded || parts[0].index != n-1 {
		t.Fatalf("storing a cached path again: loaded=%v parts=%v, want the cached parts", loaded, parts)
	}
	if got, kept := c.bytes.Load(), len(cachedPathKeys(&c)); got != n || kept != n {
		t.Fatalf("cache holds %d paths weighing %d, want %d and %d", kept, got, n, n)
	}

	published := c.fast.Load()
	for range len(*published) - 1 {
		if parts, ok := c.load(newest); !ok || parts[0].index != n-1 {
			t.Fatalf("newest path not served: %v, %v", parts, ok)
		}
	}
	if c.fast.Load() != published {
		t.Fatalf("map of %d paths copied within %d lookups", len(*published), len(*published)-1)
	}
	if _, ok := c.load(newest); !ok {
		t.Fatal("newest path not served")
	}
	if got, kept := len(*c.fast.Load()), len(cachedPathKeys(&c)); got != n || kept != n {
		t.Fatalf("published map holds %d of %d paths, want all %d", got, kept, n)
	}
	for i := range n {
		if parts, ok := c.load(strconv.Itoa(i)); !ok || parts[0].index != i {
			t.Fatalf("path %d: %v, %v", i, parts, ok)
		}
	}

	// Clearing drops the waiting paths with the published ones.
	c.clear()
	fill()
	c.clear()
	if kept := len(cachedPathKeys(&c)); kept != 0 || c.bytes.Load() != 0 {
		t.Fatalf("clear left %d paths weighing %d", kept, c.bytes.Load())
	}
	if _, ok := c.load(newest); ok {
		t.Fatal("cleared path still served")
	}
}

// Decodes that bring new paths race with decodes that ask for waiting ones, and
// with the copies both bring about. Every key must still reach its own element.
func TestPathCacheConcurrentFill(t *testing.T) {
	t.Parallel()

	type S struct {
		Items []fromTextArray `schema:"items"` // each named whole, by a path of its own
	}
	const goroutines, paths, rounds = 8, maxFastPaths / 2, 4

	d := NewDecoder()
	var wg sync.WaitGroup
	errs := make(chan error, goroutines)
	for g := range goroutines {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := range paths * rounds {
				idx := (g*paths/goroutines + i) % paths
				key := "items." + strconv.Itoa(idx)
				var s S
				if err := d.Decode(&s, map[string][]string{key: {key}}); err != nil {
					errs <- err
					return
				}
				if len(s.Items) != idx+1 || s.Items[idx][0].V != "text "+key {
					errs <- fmt.Errorf("%s decoded into %d items", key, len(s.Items))
					return
				}
			}
		}(g)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	c := &d.cache.get(reflect.TypeFor[S]()).paths
	if got := len(cachedPathKeys(c)); got != paths {
		t.Fatalf("cache holds %d paths, want %d", got, paths)
	}
	// Whatever still waits is published by the lookups that follow.
	for range paths {
		for idx := range paths {
			if _, ok := c.load("items." + strconv.Itoa(idx)); !ok {
				t.Fatalf("path %d is not cached", idx)
			}
		}
	}
	if got := len(*c.fast.Load()); got != paths {
		t.Fatalf("published map holds %d paths, want %d", got, paths)
	}
}

// A path through a map field's bare alias is the same for every key, so it is shared.
func TestMapEntryPathIsShared(t *testing.T) { //nolint:paralleltest // testing.AllocsPerRun panics in a parallel test
	type S struct {
		Attrs map[string]string `schema:"attrs"`
		Other map[string]int    `schema:"other"`
		Name  string            `schema:"name"`
	}
	d := NewDecoder()
	info := d.cache.get(reflect.TypeFor[S]())

	parse := func(key string) []pathPart {
		t.Helper()
		parts, err := d.cache.parsePathInfo(key, info)
		if err != nil {
			t.Fatalf("parsePathInfo(%q): %v", key, err)
		}
		return parts
	}
	a, b, c, o := parse("attrs.a"), parse("ATTRS.b.c"), parse("attrs.zzzzzz"), parse("other.x")
	if &a[0] != &b[0] || &a[0] != &c[0] {
		t.Error("the keys of one map field do not share a path")
	}
	if &a[0] == &o[0] || a[0].field == o[0].field {
		t.Error("two map fields share a path")
	}
	if a[0].keyStart != 0 || a[0].field.mapValue == nil {
		t.Errorf("shared path: keyStart=%d, mapValue=%v; want 0 and a map field", a[0].keyStart, a[0].field.mapValue)
	}
	if allocs := testing.AllocsPerRun(100, func() { _, _ = d.cache.parsePathInfo("attrs.colour", info) }); allocs != 0 {
		t.Errorf("parsePathInfo of a map entry allocated %v times", allocs)
	}
	if got := len(cachedPathKeys(&info.paths)); got != 0 {
		t.Errorf("the cache kept %d map entry paths", got)
	}

	// Not a map entry: a bare alias, a missing key, a field that is not a map.
	for _, key := range []string{"attrs", "attrs.", ".a", "name.x"} {
		if parts, err := d.cache.parsePathInfo(key, info); err == nil {
			if parts[0].field.mapValue != nil {
				t.Errorf("parsePathInfo(%q) named a map entry", key)
			}
		}
	}
}

// A key that names no field is rejected before the parser reserves anything.
func TestUnknownPathDoesNotAllocate(t *testing.T) { //nolint:paralleltest // testing.AllocsPerRun panics in a parallel test
	type Item struct {
		Value string `schema:"value"`
	}
	type S struct {
		Name  string `schema:"name"`
		Items []Item `schema:"items"`
	}
	d := NewDecoder()
	info := d.cache.get(reflect.TypeFor[S]())

	for _, key := range []string{"nope.x", "utm.source.medium", "NOPE.0.value", "nope.", "a.b.c.d.e.f.g.h.i.j.k.l.m.n.o.p.q.r.s.t"} {
		if _, err := d.cache.parsePathInfo(key, info); err != errInvalidPath { //nolint:errorlint // the sentinel itself, as decodeKey compares it
			t.Errorf("parsePathInfo(%q) = %v, want errInvalidPath", key, err)
		}
		if allocs := testing.AllocsPerRun(100, func() { _, _ = d.cache.parsePathInfo(key, info) }); allocs != 0 {
			t.Errorf("parsePathInfo(%q) allocated %v times", key, allocs)
		}
	}
}

// converter() must agree with the registry for every type, however they fall into slots.
func TestConverterRegistrySlots(t *testing.T) {
	t.Parallel()

	c := newCache()
	if c.converter(reflect.TypeFor[int]()) != nil {
		t.Fatal("an empty registry returned a converter")
	}

	types := slotTypes(3 * typeCacheSlots)
	registered, others := types[:typeCacheSlots/2], types[typeCacheSlots/2:]
	converterFor := func(i int) Converter {
		return func(string) reflect.Value { return reflect.ValueOf(i) }
	}
	for i, typ := range registered {
		c.registerConverter(reflect.Zero(typ).Interface(), converterFor(i))
	}

	for i, typ := range registered {
		conv := c.converter(typ)
		if conv == nil || conv.plain("").Int() != int64(i) {
			t.Fatalf("registered type %d: got the wrong converter", i)
		}
	}
	collisions := 0
	for i, typ := range others {
		if c.converter(typ) != nil {
			t.Fatalf("type %d was never registered but has a converter", i)
		}
		if c.regconv.Load().slots&(1<<typeSlot(typ)) != 0 {
			collisions++
		}
	}
	if collisions == 0 {
		t.Fatal("no unregistered type shares a slot with a registered one; the test checks nothing")
	}

	c.registerConverter(reflect.Zero(registered[0]).Interface(), converterFor(100))
	if conv := c.converter(registered[0]); conv == nil || conv.plain("").Int() != 100 {
		t.Fatal("re-registering did not replace the converter")
	}
	if conv := c.converter(registered[1]); conv == nil || conv.plain("").Int() != 1 {
		t.Fatal("re-registering lost another converter")
	}
}

// Converters registered while others are looked up never show a half-built registry.
func TestConverterRegistryConcurrent(t *testing.T) {
	t.Parallel()

	c := newCache()
	types := slotTypes(2 * typeCacheSlots)
	var wg sync.WaitGroup
	for g := range 4 {
		wg.Go(func() {
			for n := range 500 {
				typ := types[(g*13+n)%len(types)]
				if conv := c.converter(typ); conv != nil && conv.plain("").Int() != int64(slices.Index(types, typ)) {
					t.Errorf("type %d: got the converter of another type", slices.Index(types, typ))
					return
				}
			}
		})
	}
	wg.Go(func() {
		for i, typ := range types {
			c.registerConverter(reflect.Zero(typ).Interface(), func(string) reflect.Value { return reflect.ValueOf(i) })
		}
	})
	wg.Wait()
}

// The converter lookup of a type nobody registered, which is nearly every non-scalar field.
func BenchmarkConverterMiss(b *testing.B) {
	c := newCache()
	for _, typ := range slotTypes(3) {
		c.registerConverter(reflect.Zero(typ).Interface(), func(string) reflect.Value { return reflect.Value{} })
	}
	// Take the first of a few types that no registered type shares a slot with.
	var typ reflect.Type
	for _, candidate := range []reflect.Type{
		reflect.TypeFor[*int](), reflect.TypeFor[*string](), reflect.TypeFor[[]string](),
		reflect.TypeFor[*bool](), reflect.TypeFor[[]int](), reflect.TypeFor[float64](),
	} {
		if c.regconv.Load().slots&(1<<typeSlot(candidate)) == 0 {
			typ = candidate
			break
		}
	}
	if typ == nil {
		b.Skip("every candidate type shares a slot with a registered one")
	}
	b.ReportAllocs()
	for b.Loop() {
		if c.converter(typ) != nil {
			b.Fatal("unexpected converter")
		}
	}
}

// The parts and hops of a path get arrays that fit them, since the cache keeps both. It weighs
// those, and what it takes to follow the pointers that the path leads along, unless that is the
// field's, which all its paths share.
func TestPathsWeighWhatTheyTake(t *testing.T) {
	t.Parallel()

	type Row struct {
		V     int            `schema:"v"`
		Next  *Row           `schema:"next"`
		Rows  []Row          `schema:"rows"`
		Attrs map[string]int `schema:"attrs"`
	}
	type Emb struct {
		Slots []Row `schema:"slots"`
	}
	type form struct {
		Row
		List []Row `schema:"list"`
	}
	type promoted struct{ *Emb }
	far := func(steps int) int {
		return int(unsafe.Sizeof(farPart{})) + steps*int(unsafe.Sizeof(farStep{}))
	}
	for _, test := range []struct {
		key         string
		parts, hops int
		far         int
	}{
		{"list.0.v", 2, 2, 0},
		{"slots.0.v", 2, 2, 0}, // the way through the embedded pointer is the field's
		{"list.0.next.v", 2, 3, far(1)},
		{"list.12.next.next.next.v", 2, 5, far(3)},
		{"next.rows.0.v", 2, 3, far(1)},
		{"next.next.rows.0.next.next.v", 2, 6, far(2) + far(2)},
		{"next.next.attrs.", 1, 4, far(2)}, // there is room for a hop to the entry
	} {
		d := NewDecoder()
		info := d.cache.get(reflect.TypeFor[form]())
		if strings.HasPrefix(test.key, "slots") {
			info = d.cache.get(reflect.TypeFor[promoted]())
		}
		parts, err := d.cache.parsePathInfo(test.key+strings.Repeat("k", strings.Count(test.key, "attrs")), info)
		if err != nil {
			t.Fatalf("%s: %v", test.key, err)
		}
		want := len(test.key) + test.parts*int(unsafe.Sizeof(pathPart{})) + test.hops*int(unsafe.Sizeof(pathHop{})) + test.far
		if got := int(info.paths.bytes.Load()); got != want || len(parts) != test.parts || cap(parts) != test.parts {
			t.Errorf("%s weighs %d bytes with room for %d parts, want %d and %d", test.key, got, cap(parts), want, test.parts)
		}
	}
}
