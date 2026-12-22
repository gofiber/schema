package schema

import (
	"errors"
	"mime/multipart"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// splitPairs splits "a=1&b=2" into its keys and values.
func splitPairs(s string) (keys, values []string) { //nolint:nonamedreturns // the two results read best named
	for pair := range strings.SplitSeq(s, "&") {
		key, value, _ := strings.Cut(pair, "=")
		keys, values = append(keys, key), append(values, value)
	}
	return keys, values
}

// pairsMap gathers pairs into the map Decode takes.
func pairsMap(keys, values []string) map[string][]string {
	m := make(map[string][]string, len(keys))
	for i, key := range keys {
		m[key] = append(m[key], values[i])
	}
	return m
}

// With ExactNames a tagged field matches its tags as written, joined by dots,
// with plain-digit indexes. A promoted field matches only its own name. An
// untagged field still matches its Go name in any case.
func TestExactNames(t *testing.T) {
	t.Parallel()

	type Inner struct {
		Deep string `schema:"deep"`
	}
	type Host struct {
		Value string `schema:"__Host-token"`
	}
	// Mid's Auth is shadowed by session's field tagged auth.
	type Auth struct {
		Other string `schema:"other"`
	}
	type Mid struct {
		Inner
		Auth
	}
	type hidden struct {
		Hidden string `schema:"hidden"`
	}
	type session struct {
		Meta map[string]string `schema:"meta"`
		Host
		Mid
		hidden
		Auth  Inner    `schema:"auth"`
		Token string   `schema:"access_token"`
		Name  string   // untagged
		IDs   []string `schema:"ids"`
		Items []Inner  `schema:"items"`
	}
	for _, tc := range []struct {
		name, pairs string
		want        session
	}{
		{name: "exact first", pairs: "access_token=a&Access_Token=b", want: session{Token: "a"}},
		{name: "folded first", pairs: "Access_Token=b&access_token=a", want: session{Token: "a"}},
		{name: "folded alone", pairs: "ACCESS_TOKEN=b"},
		{name: "path forms", pairs: ".access_token=b&Access_Token.0=b&access_token[0]=b"},
		{name: "promoted", pairs: "__host-token=b&__Host-token=a", want: session{Host: Host{Value: "a"}}},
		{name: "through its embedded struct", pairs: "Host=b&Host.__Host-token=b&host.__Host-token=b"},
		{name: "through an unexported embedded struct", pairs: "Hidden=b&hidden=a&HIDDEN=b", want: session{hidden: hidden{"a"}}},
		{name: "two levels down", pairs: "deep=a&Inner.deep=b&Mid.Inner.deep=b", want: session{Mid: Mid{Inner: Inner{"a"}}}},
		{name: "shadowed embedded struct", pairs: "auth.other=b&Mid.Auth.other=b&other=a", want: session{Mid: Mid{Auth: Auth{"a"}}}},
		{name: "nested", pairs: "Auth.deep=b&auth.DEEP=b&auth.deep=a", want: session{Auth: Inner{"a"}}},
		{name: "nested in a slice", pairs: "items.0.deep=a&Items.0.deep=b&items.0.DEEP=b", want: session{Items: []Inner{{"a"}}}},
		{name: "index spellings", pairs: "items.0.deep=a&items.00.deep=b&items.+0.deep=b", want: session{Items: []Inner{{"a"}}}},
		{name: "map field", pairs: "meta.k=a&META.k=b&Meta.k=b", want: session{Meta: map[string]string{"k": "a"}}},
		{name: "slice", pairs: "IDS=1&ids=2", want: session{IDs: []string{"2"}}},
		{name: "untagged field folds", pairs: "NAME=john", want: session{Name: "john"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			d := NewDecoder()
			d.ExactNames(true)
			d.IgnoreUnknownKeys(true)
			keys, values := splitPairs(tc.pairs)
			src := pairsMap(keys, values)
			var viaValues, viaMap session
			if err := d.DecodeValues(&viaValues, keys, values); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if err := d.Decode(&viaMap, src); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(viaValues, tc.want) || !reflect.DeepEqual(viaMap, tc.want) {
				t.Fatalf("DecodeValues decoded %+v, Decode %+v, want %+v", viaValues, viaMap, tc.want)
			}
		})
	}
}

// A key in another spelling names no field. It is an unknown key, fills no
// required field, and leaves a default in place.
func TestExactNamesOtherSpellingsAreUnknown(t *testing.T) {
	t.Parallel()

	type Host struct {
		Value string `schema:"__Host-token,required"`
	}
	type form struct {
		Host
		Avatar *multipart.FileHeader `schema:"avatar,required"`
		Doc    *multipart.FileHeader `schema:"doc"`
		Token  string                `schema:"token,required"`
		Lang   string                `schema:"lang,default:en"`
		Nick   string                `schema:",required"`
	}
	doc := &multipart.FileHeader{Filename: "doc"}
	files := map[string][]*multipart.FileHeader{"AVATAR": {doc}, "doc": {doc}}
	keys, values := splitPairs("host.__Host-token=x&TOKEN=x&Lang=fr&NICK=n&nope=x")
	d := NewDecoder()
	d.ExactNames(true)
	d.IgnoreUnknownKeys(true)

	var got form
	requireMissing(t, d.DecodeValues(&got, keys, values, files), "Host.__Host-token", "avatar", "token")
	if want := (form{Doc: doc, Lang: "en", Nick: "n"}); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}

	d.IgnoreUnknownKeys(false)
	var multi MultiError
	err := d.DecodeValues(&form{}, keys, values, files)
	for _, key := range []string{"host.__Host-token", "TOKEN", "Lang", "AVATAR", "nope"} {
		if !errors.As(err, &multi) || !errors.As(multi[key], new(UnknownKeyError)) {
			t.Fatalf("expected %q unknown, got %v", key, err)
		}
	}
}

// A key ExactNames refuses neither provides a required field nor holds a
// default back.
func TestExactNamesRefusedKeysSettleNothing(t *testing.T) {
	t.Parallel()

	type required struct {
		Token string `schema:"token,required"`
	}
	type defaulted struct {
		Lang string `schema:"lang,default:en"`
	}
	keys, values := splitPairs("TOKEN=x&Lang=fr")
	d := NewDecoder()
	d.ExactNames(true)
	d.IgnoreUnknownKeys(true)

	requireMissing(t, d.DecodeValues(&required{}, keys, values), "token")
	var got defaulted
	if err := d.DecodeValues(&got, keys, values); err != nil || got.Lang != "en" {
		t.Fatalf("got %+v, %v, want the default", got, err)
	}
}

// Both modes on one type and one decoder. A path that one mode resolved and
// cached must not answer the other.
func TestExactNamesSharesNoPaths(t *testing.T) {
	t.Parallel()

	type Auth struct {
		Other string `schema:"other"`
	}
	type Inner struct {
		Deep string `schema:"deep"`
	}
	type target struct {
		Auth
		Field Inner  `schema:"auth"`
		Tok   string `schema:"Token"`
	}
	keys, values := splitPairs("auth.other=o&auth.deep=d&token=t")
	folded, exact := target{Auth: Auth{"o"}, Tok: "t"}, target{Field: Inner{"d"}}
	d := NewDecoder()
	d.IgnoreUnknownKeys(true)
	for _, mode := range []bool{false, true, false, true} {
		d.ExactNames(mode)
		want := folded
		if mode {
			want = exact
		}
		for range 2 { // the second decode reads the paths the first one cached
			var got target
			if err := d.DecodeValues(&got, keys, values); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != want {
				t.Fatalf("ExactNames %v: got %+v, want %+v", mode, got, want)
			}
		}
	}
}

func BenchmarkDecodeValuesExactNames(b *testing.B) {
	type session struct {
		ID    string `schema:"session_id"`
		Token string `schema:"__Host-token"`
		Theme string `schema:"theme"`
		Lang  string `schema:"lang"`
	}
	const cookies = "session_id=abc&__Host-token=t&theme=dark&lang=en&_ga=GA1.2"
	for _, bc := range []struct {
		name, query string
		exact       bool
	}{
		{"folded", cookies, false},
		{"exact", cookies, true},
		{"exact_other_spelling", cookies + "&Theme=light", true},
	} {
		keys, values := splitPairs(bc.query)
		d := NewDecoder()
		d.IgnoreUnknownKeys(true)
		d.ExactNames(bc.exact)
		var s session
		b.Run(bc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = d.DecodeValues(&s, keys, values) //nolint:errcheck // benchmark
			}
		})
	}
}

// Tags that differ only in case are two names under ExactNames, also when one
// of them is promoted.
func TestExactNamesCaseTwins(t *testing.T) {
	t.Parallel()

	type Inner struct {
		ID string `schema:"ID"`
	}
	type twins struct {
		Inner
		Lower string `schema:"token"`
		Upper string `schema:"Token"`
		ID    string `schema:"id"`
	}
	type untagged struct {
		Token string
		Upper string `schema:"TOKEN"`
	}
	d := NewDecoder()
	d.ExactNames(true)
	var u untagged
	if keys, values := splitPairs("tOkEn=a&TOKEN=b"); d.DecodeValues(&u, keys, values) != nil || u != (untagged{Token: "a", Upper: "b"}) {
		t.Fatalf("untagged twin: got %+v", u)
	}
	type below struct {
		Inner struct {
			Lower string `schema:"x"`
			Upper string `schema:"X"`
		}
	}
	var b below
	if keys, values := splitPairs("INNER.X=b&inner.x=a"); d.DecodeValues(&b, keys, values) != nil || b.Inner.Lower != "a" || b.Inner.Upper != "b" {
		t.Fatalf("twins below an untagged field: got %+v", b)
	}

	keys, values := splitPairs("token=a&Token=b&id=c&ID=d&TOKEN=x")
	src := pairsMap(keys, values)
	want := twins{Inner: Inner{ID: "d"}, Lower: "a", Upper: "b", ID: "c"}
	var viaValues, viaMap twins
	errValues, errMap := d.DecodeValues(&viaValues, keys, values), d.Decode(&viaMap, src)
	for _, err := range []error{errValues, errMap} {
		var multi MultiError
		if !errors.As(err, &multi) || len(multi) != 1 || !errors.As(multi["TOKEN"], new(UnknownKeyError)) {
			t.Fatalf("expected only TOKEN unknown, got %v", err)
		}
	}
	if viaValues != want || viaMap != want {
		t.Fatalf("DecodeValues decoded %+v, Decode %+v, want %+v", viaValues, viaMap, want)
	}
}

// A key that ExactNames sends to another field leaves the default of the field
// it would reach without ExactNames in place.
func TestExactNamesDefaultOfAnotherField(t *testing.T) {
	t.Parallel()

	type E struct {
		Value string `schema:"v,default:fallback"`
	}
	type N struct {
		Value string `schema:"v"`
	}
	type F struct {
		E
		Named N `schema:"E"`
	}
	d := NewDecoder()
	d.ExactNames(true)
	for _, tc := range []struct {
		pairs string
		want  F
	}{
		{pairs: "E.v=x", want: F{E: E{Value: "fallback"}, Named: N{Value: "x"}}},
		{pairs: "v=", want: F{}},
	} {
		keys, values := splitPairs(tc.pairs)
		var got F
		if err := d.DecodeValues(&got, keys, values); err != nil {
			t.Fatalf("%s: unexpected error: %v", tc.pairs, err)
		}
		if got != tc.want {
			t.Fatalf("%s: got %+v, want %+v", tc.pairs, got, tc.want)
		}
	}
}

// A promoted field that is shadowed at the root is reached by no key under
// ExactNames. It still gets the defaults of the struct its pointer holds.
func TestExactNamesDefaultsBehindAShadowedPointer(t *testing.T) {
	t.Parallel()

	type S struct {
		X string `schema:"x,default:dx"`
	}
	type E struct {
		P *S `schema:"p"`
	}
	type root struct {
		E
		P string `schema:"p"`
	}
	d := NewDecoder()
	d.ExactNames(true)
	got := root{E: E{P: &S{}}}
	if err := d.DecodeValues(&got, []string{"p"}, []string{"v"}); err != nil {
		t.Fatal(err)
	}
	if got.P != "v" || got.E.P.X != "dx" {
		t.Fatalf("got %+v, P.X %q", got, got.E.P.X)
	}
}

// A key in another case below an embedded pointer is unknown and fills no
// required field, even where no precomputed path reaches.
func TestExactNamesOtherSpellingBelowAPointer(t *testing.T) {
	t.Parallel()

	type Host struct {
		Value string `schema:"__Host-token,required"`
	}
	type form struct {
		*Host
	}
	d := NewDecoder()
	d.ExactNames(true)
	for _, key := range []string{"Host.__host-token", "Host.__HOST-TOKEN"} {
		var multi MultiError
		if err := d.DecodeValues(&form{}, []string{key}, []string{"x"}); !errors.As(err, &multi) || !errors.As(multi[key], new(UnknownKeyError)) {
			t.Fatalf("expected %s unknown, got %v", key, err)
		}
	}
	d.IgnoreUnknownKeys(true)
	requireMissing(t, d.DecodeValues(&form{}, []string{"Host.__host-token"}, []string{"x"}), "Host.__Host-token")
}

// A key fills only the required field it names, and not a twin whose tag
// differs only in case. This holds below a struct too, and an empty key zeroes
// only its own field.
func TestExactNamesRequiredTwin(t *testing.T) {
	t.Parallel()

	type In struct {
		X string `schema:"x"`
	}
	type form struct {
		Lower string `schema:"token"`
		Upper string `schema:"Token,required"`
		A     In     `schema:"inner"`
		B     In     `schema:"Inner,required"`
	}
	for _, zeroEmpty := range []bool{false, true} {
		d := NewDecoder()
		d.ExactNames(true)
		d.ZeroEmpty(zeroEmpty)
		for _, tc := range []struct {
			pairs   string
			missing []string
		}{
			{pairs: "token=a&inner.x=a", missing: []string{"Token", "Inner"}},
			{pairs: "Token=b&Inner.x=b"},
			{pairs: "Token=b&token=&Inner.x=b&inner.x="},
			{pairs: "Token=&Inner.x=b", missing: []string{"Token"}},
		} {
			keys, values := splitPairs(tc.pairs)
			for _, err := range []error{d.DecodeValues(&form{}, keys, values), d.Decode(&form{}, pairsMap(keys, values))} {
				if len(tc.missing) > 0 {
					requireMissing(t, err, tc.missing...)
				} else if err != nil {
					t.Fatalf("zeroEmpty %v, %s: %v", zeroEmpty, tc.pairs, err)
				}
			}
		}
	}
}

// A key that reaches another field fills no required field and keeps no default
// away. That includes a key through the name of an embedded struct that a field
// shadows, and one through the Go name of an untagged field that a tag takes.
func TestExactNamesRequiredOfAnotherField(t *testing.T) {
	t.Parallel()

	type E struct {
		Value string `schema:"v,required"`
	}
	type N struct {
		Value string `schema:"v"`
	}
	type shadowed struct {
		E
		Named N `schema:"E"`
	}
	type lowerTag struct {
		E
		Named N `schema:"e"`
	}
	type untagged struct {
		Token string `schema:",required"`
		Other string `schema:"Token"`
	}
	for _, zeroEmpty := range []bool{false, true} {
		d := NewDecoder()
		d.ExactNames(true)
		d.ZeroEmpty(zeroEmpty)
		for _, tc := range []struct {
			dst     func() any
			pairs   string
			missing []string
		}{
			{dst: func() any { return &shadowed{} }, pairs: "E.v=x", missing: []string{"E.v"}},
			{dst: func() any { return &shadowed{} }, pairs: "v=x"},
			{dst: func() any { return &shadowed{} }, pairs: "v=x&E.v="},
			{dst: func() any { return &shadowed{} }, pairs: "E.v=&v=x"},
			{dst: func() any { return &lowerTag{} }, pairs: "e.v=x", missing: []string{"E.v"}},
			{dst: func() any { return &untagged{} }, pairs: "Token=x", missing: []string{"Token"}},
			{dst: func() any { return &untagged{} }, pairs: "token=x"},
			{dst: func() any { return &untagged{} }, pairs: "TOKEN=x"},
		} {
			keys, values := splitPairs(tc.pairs)
			for _, err := range []error{d.DecodeValues(tc.dst(), keys, values), d.Decode(tc.dst(), pairsMap(keys, values))} {
				if len(tc.missing) > 0 {
					requireMissing(t, err, tc.missing...)
				} else if err != nil {
					t.Fatalf("zeroEmpty %v, %s: %v", zeroEmpty, tc.pairs, err)
				}
			}
		}
	}

	type untaggedDefault struct {
		Token string `schema:",default:d"`
		Other string `schema:"Token"`
	}
	d := NewDecoder()
	d.ExactNames(true)
	var got untaggedDefault
	if err := d.DecodeValues(&got, []string{"Token"}, []string{"x"}); err != nil || got != (untaggedDefault{Token: "d", Other: "x"}) {
		t.Fatalf("got %+v, %v, want the default beside the twin's value", got, err)
	}
}

// A required field that no key reaches, with ExactNames or without, stays
// required and is reported missing. One case is a field promoted from an
// embedded struct but shadowed, another the second of two fields with one tag.
func TestExactNamesShadowedRequiredStaysRequired(t *testing.T) {
	t.Parallel()

	type E struct {
		Value string `schema:"v,required"`
	}
	type F struct {
		E
		Other string `schema:"v"`
	}
	type second struct {
		First  string `schema:"v"`
		Second string `schema:"v,required"`
	}
	for _, exact := range []bool{false, true} {
		d := NewDecoder()
		d.ExactNames(exact)
		for _, keys := range [][]string{nil, {"v"}} {
			values := make([]string, len(keys))
			requireMissing(t, d.DecodeValues(&F{}, keys, values), "E.v")
			requireMissing(t, d.Decode(&F{}, pairsMap(keys, values)), "E.v")
			requireMissing(t, d.DecodeValues(&second{}, keys, values), "v")
			requireMissing(t, d.Decode(&second{}, pairsMap(keys, values)), "v")
		}
		// The key is the first field's.
		var s second
		requireMissing(t, d.DecodeValues(&s, []string{"v"}, []string{"x"}), "v")
		if s != (second{First: "x"}) {
			t.Fatalf("exact %v: decoded %+v, want the value in the first field", exact, s)
		}
	}
}

// The second of two fields with one tag is reached by no key under ExactNames,
// so the struct its pointer holds takes its defaults.
func TestExactNamesFieldNoKeyReaches(t *testing.T) {
	t.Parallel()

	type S struct {
		X string `schema:"x,default:dx"`
	}
	type root struct {
		A *S `schema:"p"`
		B *S `schema:"p"`
	}
	d := NewDecoder()
	d.ExactNames(true)
	got := root{A: &S{}, B: &S{}}
	if err := d.DecodeValues(&got, []string{"p.x"}, []string{"a"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.A.X != "a" || got.B.X != "dx" {
		t.Fatalf("got A.X=%q B.X=%q, want a and dx", got.A.X, got.B.X)
	}
}

// A required field without a name in its tag takes any case, so a key in
// another case below it fills it.
func TestExactNamesRequiredUntaggedParent(t *testing.T) {
	t.Parallel()

	type Item struct {
		Name string `schema:"name"`
	}
	type In struct {
		X string `schema:"x"`
	}
	type form struct {
		Items []Item            `schema:",required"`
		Meta  map[string]string `schema:",required"`
		Inner In                `schema:",required"`
	}
	d := NewDecoder()
	d.ExactNames(true)
	keys, values := splitPairs("items.0.name=a&meta.k=b&inner.x=c")
	var got form
	if err := d.DecodeValues(&got, keys, values); err != nil {
		t.Fatalf("DecodeValues: %v", err)
	}
	src := pairsMap(keys, values)
	if err := d.Decode(&form{}, src); err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if len(got.Items) != 1 || got.Items[0].Name != "a" || got.Meta["k"] != "b" || got.Inner.X != "c" {
		t.Fatalf("got %+v", got)
	}
}

// A key in another case below an untagged required field fills it even when the
// cached path it is compared with holds another build of a type's metadata than
// the cache serves.
func TestExactNamesRequiredWithTwoBuildsOfOneType(t *testing.T) {
	t.Parallel()

	type Item struct {
		Name string `schema:"name"`
	}
	type form struct {
		Items []Item `schema:",required"`
		Owner *Item  `schema:",required"`
	}
	d := NewDecoder()
	d.ExactNames(true)
	if err := d.Decode(&form{}, map[string][]string{"Items.0.name": {"a"}, "Owner.name": {"b"}}); err != nil {
		t.Fatalf("first Decode: %v", err)
	}
	// Drop Item's metadata, as if the build the cached paths hold had lost the race.
	typ := reflect.TypeFor[Item]()
	d.cache.m.Delete(typ)
	for i := range d.cache.slots {
		if e := d.cache.slots[i].Load(); e != nil && e.typ == typ {
			d.cache.slots[i].Store(nil)
		}
	}

	keys, values := splitPairs("items.0.name=c&owner.name=d")
	var got form
	if err := d.DecodeValues(&got, keys, values); err != nil {
		t.Fatalf("DecodeValues: %v, with %+v decoded", err, got)
	}
	if err := d.Decode(&form{}, pairsMap(keys, values)); err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if len(got.Items) != 1 || got.Items[0].Name != "c" || got.Owner == nil || got.Owner.Name != "d" {
		t.Fatalf("got %+v", got)
	}
}

// A key in another case below an untagged required field fills it whichever of
// a decoder's first calls built the metadata of the element's type. Calls
// racing to build it all get one build, the one that the paths they cache hold.
func TestExactNamesRequiredAfterRacingFirstDecodes(t *testing.T) {
	type Item struct {
		Name string `schema:"name"`
	}
	type form struct {
		Items []Item `schema:",required"`
	}
	for n := range 1000 {
		d := NewDecoder()
		d.ExactNames(true)
		var wg sync.WaitGroup
		start := make(chan struct{})
		for range 8 {
			wg.Go(func() {
				<-start
				if err := d.Decode(&form{}, map[string][]string{"Items.0.name": {"a"}}); err != nil {
					t.Errorf("first Decode: %v", err)
				}
			})
		}
		close(start)
		wg.Wait()
		var got form
		if err := d.Decode(&got, map[string][]string{"items.0.name": {"b"}}); err != nil {
			t.Fatalf("decoder %d: %v, with Items decoded to %+v", n, err, got.Items)
		}
	}
}

// The direct paths are capped, so twins must be found from the fields and not
// from the paths that made it under the cap.
func TestExactNamesTwinsPastTheDirectPathCap(t *testing.T) {
	t.Parallel()

	fields := []reflect.StructField{
		{Name: "Lower", Type: reflect.TypeFor[string](), Tag: `schema:"x"`},
		{Name: "Upper", Type: reflect.TypeFor[string](), Tag: `schema:"X"`},
	}
	for i := range 2 * maxDirectPaths {
		fields = append(fields, reflect.StructField{Name: "F" + strconv.Itoa(i), Type: reflect.TypeFor[string]()})
	}
	outer := reflect.StructOf([]reflect.StructField{{Name: "Inner", Type: reflect.StructOf(fields)}})
	for range 20 { // the cap keeps the child's paths in map order
		d := NewDecoder()
		d.ExactNames(true)
		v := reflect.New(outer)
		if err := d.DecodeValues(v.Interface(), []string{"INNER.X", "inner.x"}, []string{"b", "a"}); err != nil {
			t.Fatal(err)
		}
		if in := v.Elem().Field(0); in.Field(0).String() != "a" || in.Field(1).String() != "b" {
			t.Fatalf("got Lower %q, Upper %q", in.Field(0).String(), in.Field(1).String())
		}
	}
}

// A tag longer than the keys folded on the stack is refused in another case too.
func TestExactNamesLongTagInAnotherCase(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("Ab", maxDirectKeyLen)
	inner := reflect.StructOf([]reflect.StructField{{Name: "V", Type: reflect.TypeFor[string](), Tag: reflect.StructTag(`schema:"` + long + `"`)}})
	outer := reflect.StructOf([]reflect.StructField{{Name: "P", Type: reflect.PointerTo(inner), Tag: `schema:"p"`}})
	d := NewDecoder()
	d.ExactNames(true)
	for _, key := range []string{"p." + strings.ToLower(long), "p." + strings.ToUpper(long)} {
		var multi MultiError
		if err := d.DecodeValues(reflect.New(outer).Interface(), []string{key}, []string{"v"}); !errors.As(err, &multi) || !errors.As(multi[key], new(UnknownKeyError)) {
			t.Fatalf("expected %s unknown, got %v", key[:10], err)
		}
	}
	v := reflect.New(outer)
	if err := d.DecodeValues(v.Interface(), []string{"p." + long}, []string{"v"}); err != nil || v.Elem().Field(0).Elem().Field(0).String() != "v" {
		t.Fatalf("as written: %v", err)
	}
	v = reflect.New(outer)
	if err := NewDecoder().DecodeValues(v.Interface(), []string{"p." + strings.ToUpper(long)}, []string{"v"}); err != nil || v.Elem().Field(0).Elem().Field(0).String() != "v" {
		t.Fatalf("folded without ExactNames: %v", err)
	}
}

// Under ExactNames a Go name still matches in any case. But a key spelled as
// another field's name, whether a Go name or a tag, names that field.
func TestExactNamesUntaggedTwins(t *testing.T) {
	t.Parallel()

	type S struct {
		Url  string //nolint:revive // two names that differ only in case
		URL  string
		Tag  string `schema:"url"`
		Id   string `schema:"id"` //nolint:revive // as Url
		ID   string
		Name string
		NAME string
		Last string `schema:"NAME"`
	}
	d := NewDecoder()
	d.ExactNames(true)
	keys, values := splitPairs("Url=a&URL=b&url=c&id=d&ID=e&Name=f&NAME=g")
	want := S{Url: "a", URL: "b", Tag: "c", Id: "d", ID: "e", Name: "f", Last: "g"}
	var got S
	if err := d.DecodeValues(&got, keys, values); err != nil || got != want {
		t.Errorf("got %+v and %v, want %+v", got, err, want)
	}
	// Another spelling names the first of them, and none if that is a tag.
	keys, values = splitPairs("uRL=a&nAME=f&iD=e")
	want = S{Url: "a", Name: "f"}
	got = S{}
	var multi MultiError
	if err := d.DecodeValues(&got, keys, values); !errors.As(err, &multi) || len(multi) != 1 || !errors.As(multi["iD"], new(UnknownKeyError)) || got != want {
		t.Errorf("got %+v and %v, want %+v and iD unknown", got, err, want)
	}
}

// Tags can take the exact spelling of a Go name and leave it only others. Those
// others then provide the field.
func TestExactNamesRequiredBesideTagsSpelledAsItIs(t *testing.T) {
	t.Parallel()

	type S struct {
		Ab  string `schema:",required"`
		Tag string `schema:"Ab"`
		Low string `schema:"ab"`
		Up  string `schema:"AB"`
	}
	type two struct {
		Ab  string `schema:",required"`
		Tag string `schema:"Ab"`
		Low string `schema:"ab"`
	}
	d := NewDecoder()
	d.ExactNames(true)
	var s S
	if err := d.DecodeValues(&s, []string{"aB"}, []string{"v"}); err != nil || s.Ab != "v" {
		t.Errorf("aB: got %+v and %v, want Ab set", s, err)
	}
	s = S{}
	requireMissing(t, d.DecodeValues(&s, []string{"Ab", "ab", "AB"}, []string{"1", "2", "3"}), "Ab")
	if want := (S{Tag: "1", Low: "2", Up: "3"}); s != want {
		t.Errorf("got %+v, want %+v", s, want)
	}
	for _, key := range []string{"AB", "aB"} {
		var s two
		if err := d.DecodeValues(&s, []string{key}, []string{"v"}); err != nil || s.Ab != "v" {
			t.Errorf("%s: got %+v and %v, want Ab set", key, s, err)
		}
	}
	var none struct { // the tags take both spellings there are
		A   string `schema:",required"`
		Tag string `schema:"A"`
		Low string `schema:"a"`
	}
	requireMissing(t, d.DecodeValues(&none, []string{"a", "A"}, []string{"1", "2"}), "A")
}

type TwinTagged struct {
	Tag string `schema:"Id,required"`
}

// A promoted field's tag comes before a Go name spelled like it, even when
// another Go name differs from that one only in case. The Go name used to take
// the key, and no key provided the promoted field.
func TestExactNamesPromotedTagBesideUntaggedTwins(t *testing.T) {
	t.Parallel()

	type S struct {
		TwinTagged
		ID string
		Id string //nolint:revive // two names that differ only in case
	}
	d := NewDecoder()
	d.ExactNames(true)
	keys, values := splitPairs("Id=a&ID=b")
	want := S{TwinTagged: TwinTagged{Tag: "a"}, ID: "b"}
	var got S
	if err := d.DecodeValues(&got, keys, values); err != nil || got != want {
		t.Errorf("got %+v and %v, want %+v", got, err, want)
	}
}

type TwinEmbedded struct {
	Other string `schema:"other"`
}

// An embedded struct tagged with a field's Go name does not take the name from
// the field, even when another Go name differs from it only in case.
func TestExactNamesUntaggedTwinsBesideAnEmbeddedTag(t *testing.T) {
	t.Parallel()

	type S struct {
		TwinEmbedded `schema:"Id"`
		ID           string
		Id           string //nolint:revive // two names that differ only in case
	}
	d := NewDecoder()
	d.ExactNames(true)
	keys, values := splitPairs("Id=a&ID=b&other=c")
	want := S{TwinEmbedded: TwinEmbedded{Other: "c"}, ID: "b", Id: "a"}
	var got S
	if err := d.DecodeValues(&got, keys, values); err != nil || got != want {
		t.Errorf("got %+v and %v, want %+v", got, err, want)
	}
}
