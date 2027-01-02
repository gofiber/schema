package schema

import (
	"errors"
	"reflect"
	"runtime"
	"strconv"
	"sync"
	"testing"

	"github.com/gofiber/utils/v2"
)

// sharingDecoder returns a decoder that shares its metadata through store.
func sharingDecoder(store *metaStore) *Decoder {
	d := NewDecoder()
	d.cache.store = store
	return d
}

// Decoders of one configuration share the metadata of a type, and each keeps the paths its
// keys were parsed to for itself. What does not bear on the metadata does not keep them apart,
// among it what their converters do.
func TestDecodersShareMetadata(t *testing.T) {
	t.Parallel()

	type level int
	type target struct {
		Name string `schema:"name" form:"name"`
		One  level
		Many []level
		By   map[string]level
	}
	convert := func(value any, n level) func(*Decoder) {
		return func(d *Decoder) { d.RegisterConverter(value, func(string) reflect.Value { return reflect.ValueOf(n) }) }
	}
	store, typ, plain := &metaStore{max: 100}, reflect.TypeFor[target](), func(*Decoder) {}
	for name, tt := range map[string]struct {
		a, b   func(*Decoder)
		shared bool
	}{
		"other options":                  {plain, func(d *Decoder) { d.ZeroEmpty(true); d.IgnoreUnknownKeys(true); d.MaxSize(1) }, true},
		"another tag for a while":        {plain, func(d *Decoder) { d.SetAliasTag("form"); d.cache.get(typ); d.SetAliasTag("schema") }, true},
		"a nil converter":                {plain, func(d *Decoder) { d.RegisterConverter(level(0), nil) }, true},
		"another tag":                    {plain, func(d *Decoder) { d.SetAliasTag("form") }, false},
		"exact names":                    {plain, func(d *Decoder) { d.ExactNames(true) }, false},
		"a converter":                    {plain, convert(level(0), 1), false},
		"another converter for the type": {convert(level(0), 1), convert(level(0), 2), true},
		"a converter for another type":   {convert(level(0), 1), convert(target{}, 1), false},
		"one more converter":             {convert(level(0), 1), func(d *Decoder) { convert(level(0), 1)(d); convert(target{}, 1)(d) }, false},
	} {
		a, b := sharingDecoder(store), sharingDecoder(store)
		tt.a(a)
		tt.b(b)
		if a, b := a.cache.get(typ), b.cache.get(typ); a == b || (a.structMeta == b.structMeta) != tt.shared {
			t.Errorf("%s: shares metadata %v, want %v, and paths %v", name, a.structMeta == b.structMeta, tt.shared, a == b)
		}
	}
	for n := range level(3) {
		d := sharingDecoder(store)
		convert(level(0), n)(d)
		var got target
		err := d.Decode(&got, map[string][]string{"one": {"x"}, "many": {"x", "y"}, "by.k": {"x"}})
		if want := (target{One: n, Many: []level{n, n}, By: map[string]level{"k": n}}); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("got %+v and error %v, want %+v", got, err, want)
		}
	}
	for _, c := range store.caches {
		if vc := c.converter(reflect.TypeFor[level]()); vc != nil && (vc.plain != nil || vc.withErr != nil) {
			t.Error("the store has to know of the converter, and must not keep it")
		}
	}
}

// Some of the metadata is worked out when a call first asks for it. A decoder that is
// reconfigured meanwhile must not leave what it finds under its new configuration in metadata
// that decoders of the old one share.
func TestReconfiguredDecoderLeavesSharedMetadataAlone(t *testing.T) {
	t.Parallel()

	type part struct {
		Code string `a:"code,required" b:"code"`
	}
	type line struct {
		SKU   string `a:"sku,required" b:"sku"`
		Parts []part `a:"parts" b:"parts"`
	}
	type target struct {
		Lines []line `a:"lines" b:"lines"`
	}
	store := &metaStore{max: 100}
	d, other := sharingDecoder(store), sharingDecoder(store)
	d.SetAliasTag("a")
	other.SetAliasTag("a")
	// What a call of d has at hand when the other tag comes.
	root, elem := d.cache.get(reflect.TypeFor[target]()), d.cache.get(reflect.TypeFor[line]())
	d.SetAliasTag("b")
	if n := len(elem.elementPlan().checks); n != 1 || !root.checksElements() || !elem.checksElements() {
		t.Errorf("the element has %d checks, want 1 and one below", n)
	}
	src := map[string][]string{"lines.0.parts.0.code": {""}}
	if err := d.Decode(new(target), src); err != nil {
		t.Errorf("tag b requires nothing: %v", err)
	}
	if errs, _ := errors.AsType[MultiError](other.Decode(new(target), src)); len(errs) != 2 {
		t.Errorf("tag a requires both fields: %v", errs)
	}
}

// A program that makes types or tags at run time does not fill the memory with what is known of
// them. A store keeps the first few, whoever asks for them, under a tag of its own.
func TestStoreKeepsTheFirstTypes(t *testing.T) {
	t.Parallel()

	const bound = 4
	types, tag, store := slotTypes(3*bound), []byte("tag"), &metaStore{max: bound}
	meta := func(tag string, typ reflect.Type) *structMeta {
		d := sharingDecoder(store)
		d.SetAliasTag(tag)
		return d.cache.get(typ).structMeta
	}
	first := map[reflect.Type]*structMeta{}
	for i, typ := range types {
		first[typ] = meta(utils.UnsafeString(tag), typ)
		if again := meta("tag", typ); (again == first[typ]) != (i < bound) {
			t.Errorf("type %d is kept: %v", i, again == first[typ])
		}
	}
	copy(tag, "???")
	for i, typ := range types {
		if again := meta("tag", typ); (again == first[typ]) != (i < bound) {
			t.Errorf("type %d is kept after the caller's tag changed: %v", i, again == first[typ])
		}
		if meta("other", typ) == nil {
			t.Errorf("type %d is unknown by another tag", i)
		}
	}
	if n := store.types.Load(); n != bound || len(store.caches) != 1 {
		t.Errorf("the store holds %d types in %d caches", n, len(store.caches))
	}
	// Two calls can miss a cache at the same time. The second one gets what the first one made.
	config := metaConfig{tag: "tag"}
	if made := store.caches[config]; made == nil || store.add(config, nil) != made {
		t.Error("the store has made a second cache for a configuration")
	}
}

// An interface holds a value itself if that is a pointer and nothing else.
func TestHeldAsItself(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		value any
		want  bool
	}{
		{new(int), true}, {map[int]int{}, true}, {func() {}, true}, {[1]*int{}, true}, {struct{ P *int }{}, true},
		{0, false}, {uintptr(0), false}, {"", false}, {struct{}{}, false}, {[2]*int{}, false}, {[]int{}, false},
	} {
		if got := heldAsItself(reflect.TypeOf(tt.value)); got != tt.want {
			t.Errorf("%T: got %v, want %v", tt.value, got, tt.want)
		}
	}
}

// Goroutines can share a decoder from the first call on. What several find out at the same time is
// the same for all.
func TestFirstCallsAtTheSameTime(t *testing.T) {
	t.Parallel()

	keys := keysOfRows("rows.#.n rows.#.attrs.a# links.#.rows.0.n sub.rows.#.rows.1.labels.b# ROWS.#.links.#.m labels.#", 0, 1, 2)
	values := make([]string, len(keys))
	for i := range values {
		values[i] = strconv.Itoa(i)
	}
	var want roomForm
	if err := NewDecoder().DecodeValues(&want, keys, values); err != nil {
		t.Fatal(err)
	}
	types := slotTypes(64)
	for range 30 {
		d, store := NewDecoder(), &metaStore{max: 100}
		var metas [8]*structMeta
		var wg sync.WaitGroup
		for g := range metas {
			wg.Go(func() {
				metas[g] = sharingDecoder(store).cache.get(types[0]).structMeta
				for i := range types {
					i = (i + 8*g) % len(types)
					name, form := "F"+strconv.Itoa(i), reflect.New(types[i])
					if err := d.Decode(form.Interface(), map[string][]string{name: {name}}); err != nil || form.Elem().Field(0).String() != name {
						t.Errorf("%s: got %v and error %v", name, form, err)
					}
				}
				for range 3 {
					var got, mapped roomForm
					if err := errors.Join(d.DecodeValues(&got, keys, values), d.Decode(&mapped, pairsMap(keys, values))); err != nil || !reflect.DeepEqual(got, want) || !reflect.DeepEqual(mapped, want) {
						t.Errorf("got %+v and %+v with error %v, want %+v", got, mapped, err, want)
					}
				}
			})
		}
		wg.Wait()
		for g := range metas {
			if metas[g] != metas[0] {
				t.Error("racing builds returned different metadata")
			}
		}
	}
}

// After the first call with a type of destination, what is known of it is found by the address of
// that type alone, until the decoder is reconfigured. A nil pointer is refused all the same, and
// so is the struct itself, whose type the decoder knows as well.
func TestDestinationsFoundByTheirType(t *testing.T) {
	t.Parallel()

	type S struct{ A int }
	d, typ := NewDecoder(), reflect.TypeFor[*S]()
	for _, tag := range []string{"schema", "form"} {
		if d.SetAliasTag(tag); d.cache.types.find(typeAddr(typ)) != nil {
			t.Fatal("found before the first call")
		}
		for range 2 {
			var got S
			if err := d.Decode(&got, map[string][]string{"A": {"1"}}); err != nil || got.A != 1 {
				t.Fatalf("got %+v and error %v", got, err)
			}
			for name, err := range map[string]error{
				"Decode":       d.Decode((*S)(nil), map[string][]string{"A": {"1"}}),
				"DecodeValues": d.DecodeValues((*S)(nil), []string{"A"}, []string{"1"}),
				"by value":     d.Decode(got, map[string][]string{"A": {"1"}}),
			} {
				if !errors.Is(err, errNotPointerToStruct) {
					t.Errorf("%s of no pointer to a struct: got error %v", name, err)
				}
			}
		}
		info := d.cache.get(typ.Elem())
		if got := d.cache.types.find(typeAddr(typ)); got == nil || *got != (typeInfo{info: info, meta: info.structMeta}) {
			t.Errorf("tag %q: the destination's type leads to %v", tag, got)
		}
	}
	// A Decoder that NewDecoder did not make cannot decode. It says so, and does not panic.
	for _, d := range []*Decoder{nil, {}} {
		var fromMap, fromPairs runtime.Error
		if !errors.As(d.Decode(new(S), map[string][]string{"A": {"1"}}), &fromMap) || !errors.As(d.DecodeValues(new(S), []string{"A"}, []string{"1"}), &fromPairs) || d.Decode(S{}, nil) == nil {
			t.Errorf("%+v: got errors %v and %v, want those of the runtime", d, fromMap, fromPairs)
		}
	}
}

// What a call finds out about its struct is not left for later calls if the decoder was
// reconfigured meanwhile.
func TestReconfiguredWhileACallFindsOut(t *testing.T) {
	t.Parallel()

	c, typ := newCache(), reflect.TypeFor[*struct{ A int }]()
	whileItWaits(t, &c.l, func() { c.get(typ.Elem()) }, c.reset)
	if c.types.find(typeAddr(typ.Elem())) != nil {
		t.Error("a later call finds the struct that the one before built")
	}
	c.get(typ.Elem())
	whileItWaits(t, &c.l, func() { c.getRoot(typ) }, c.reset)
	if c.types.find(typeAddr(typ)) != nil {
		t.Error("a later call finds what the one before found out")
	}
}

// With ExactNames, the spelling of a key is looked at after the key is parsed. If the decoder was
// reconfigured in between, the names in it can lead to fields of other types than before, or to none.
func TestReconfiguredBeforeTheSpellingIsLookedAt(t *testing.T) {
	t.Parallel()

	type inner struct {
		Name  string    `schema:"name" other:"sub"`
		Lines []TailEmb `schema:"lines" other:"name"`
		Sub   TailEmb   `schema:"sub" other:"lines"`
	}
	type form struct {
		In inner `schema:"in" other:"in"`
	}
	for _, key := range []string{"in.name", "in.lines.0.extra", "in.sub.extra"} {
		c := newCache()
		c.exact = true
		info := c.get(reflect.TypeFor[form]())
		parts, err := c.parsePathInfo(key, info)
		if err != nil || c.spelledOther(key, parts, info.structMeta) {
			t.Fatalf("%s names no field: %v", key, err)
		}
		c.tag = "other"
		c.reset()
		if !c.spelledOther(key, parts, info.structMeta) {
			t.Errorf("%s still names a field as it is spelled", key)
		}
	}
}
