package schema

import (
	"errors"
	"math/rand/v2"
	"mime/multipart"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// valuesTarget exercises every way a key reaches a field. It has scalars and
// their pointers, slices built from repeated keys and from commas, nested and
// embedded structs, slices of structs addressed by index, TextUnmarshaler and
// custom-converter types, required keys and defaults.
type valuesTarget struct {
	Embedded
	Time    time.Time      `schema:"time"`
	Nested  valuesNested   `schema:"nested"`
	PNested *valuesNested  `schema:"pnested"`
	Custom  valuesCustom   `schema:"custom"`
	PStr    *string        `schema:"pstr"`
	Rude    rudeBool       `schema:"rude"`
	Str     string         `schema:"str"`
	Strs    []string       `schema:"strs"`
	Ints    []int          `schema:"ints"`
	Items   []valuesNested `schema:"items"`
	Named   []IntAlias     `schema:"named"`
	Float   float64        `schema:"float"`
	Int     int            `schema:"int"`
	Def     int            `schema:"def,default:42"`
	Req     string         `schema:"req,required"`
	Bool    bool           `schema:"bool"`
}

type Embedded struct {
	Emb string `schema:"emb"`
}

// valuesCustom decodes through a registered converter.
type valuesCustom struct {
	S string
}

type valuesNested struct {
	A    string `schema:"a"`
	B    []int  `schema:"b"`
	NReq string `schema:"nreq,required"`
}

// decodeBoth decodes pairs through DecodeValues and through Decode, into
// fresh values of the same type, and returns both results.
func decodeBoth[T any](t *testing.T, d *Decoder, keys, values []string) (viaValues, viaMap T, errValues, errMap error) { //nolint:nonamedreturns,gocritic // the four results read best named
	t.Helper()
	m := make(map[string][]string, len(keys))
	for i, key := range keys {
		m[key] = append(m[key], values[i])
	}
	errValues = d.DecodeValues(&viaValues, keys, values)
	errMap = d.Decode(&viaMap, m)
	return viaValues, viaMap, errValues, errMap
}

// requireSameErrors requires two decode errors to report the same keys with
// the same messages.
func requireSameErrors(t *testing.T, want, got error, context string) {
	t.Helper()
	if (want == nil) != (got == nil) {
		t.Fatalf("%s: Decode returned %v, DecodeValues %v", context, want, got)
	}
	if want == nil {
		return
	}
	var wantMulti, gotMulti MultiError
	if !errors.As(want, &wantMulti) || !errors.As(got, &gotMulti) {
		if want.Error() != got.Error() {
			t.Fatalf("%s: Decode returned %q, DecodeValues %q", context, want, got)
		}
		return
	}
	if len(wantMulti) != len(gotMulti) {
		t.Fatalf("%s: Decode reported %v, DecodeValues %v", context, wantMulti, gotMulti)
	}
	for key, err := range wantMulti {
		if gotErr, ok := gotMulti[key]; !ok || gotErr.Error() != err.Error() {
			t.Fatalf("%s: key %q: Decode reported %v, DecodeValues %v", context, key, err, gotMulti[key])
		}
	}
}

// TestDecodeValuesMatchesDecode compares DecodeValues with Decode. It generates
// pairs with repeated keys, adjacent and apart, empty values, and unknown and
// malformed keys, and tries every decoder option. DecodeValues must decode what
// Decode decodes from the map the same pairs make, and report the same errors.
func TestDecodeValuesMatchesDecode(t *testing.T) {
	t.Parallel()

	keyPool := []string{
		"str", "Str", "pstr", "strs", "ints", "int", "float", "bool", "rude",
		"time", "custom", "named", "emb", "def", "req", "nested.a", "nested.b",
		"nested.nreq", "pnested.a", "pnested.nreq", "items.0.a", "items.1.b",
		"items.3.nreq", "unknown", "nested.unknown", "items.x.a", "items.1001.a", "",
		"nested", "pnested", ".", "a..b",
	}
	valuePool := []string{
		"", "x", "1", "2", "-3", "4.5", "true", "on", "no", "1,2", "a,b,", "nope",
		"2006-01-02T15:04:05Z", "99999999999999999999",
	}

	rng := rand.New(rand.NewPCG(7, 11)) //nolint:gosec // deterministic test input, not security
	for _, option := range []func(*Decoder){
		func(*Decoder) {},
		func(d *Decoder) { d.IgnoreUnknownKeys(true) },
		func(d *Decoder) { d.ZeroEmpty(true) },
		func(d *Decoder) { d.IgnoreUnknownKeys(true); d.ZeroEmpty(true) },
	} {
		d := NewDecoder()
		option(d)
		d.RegisterConverter(valuesCustom{}, func(s string) reflect.Value {
			if s == "nope" {
				return reflect.Value{}
			}
			return reflect.ValueOf(valuesCustom{S: s})
		})
		for round := range 3000 {
			n := rng.IntN(12)
			keys := make([]string, 0, n)
			values := make([]string, 0, n)
			for range n {
				key := keyPool[rng.IntN(len(keyPool))]
				// The keys that differ from "str" only in case name one field
				// between them, which Decode resolves in map order: keep one.
				if key == "Str" && slices.Contains(keys, "str") || key == "str" && slices.Contains(keys, "Str") {
					continue
				}
				value := func() string { return valuePool[rng.IntN(len(valuePool))] }
				keys = append(keys, key)
				values = append(values, value())
				// Now and then repeat the key, next to it or later on.
				if rng.IntN(4) == 0 {
					keys = append(keys, key)
					values = append(values, value())
				}
			}

			viaValues, viaMap, errValues, errMap := decodeBoth[valuesTarget](t, d, keys, values)
			context := "round " + strconv.Itoa(round) + " pairs " + pairsString(keys, values)
			requireSameErrors(t, errMap, errValues, context)
			if !reflect.DeepEqual(viaMap, viaValues) {
				t.Fatalf("%s: Decode decoded %+v, DecodeValues %+v", context, viaMap, viaValues)
			}
		}
	}
}

func pairsString(keys, values []string) string {
	var b strings.Builder
	for i := range keys {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(keys[i] + "=" + values[i])
	}
	return b.String()
}

// TestDecodeValuesGroupsKeys pins how pairs of one key become its values. They
// keep the order given, whether the pairs are adjacent or not, and past the
// pairs grouped on the stack. The key is found again when required keys and
// defaults look it up.
func TestDecodeValuesGroupsKeys(t *testing.T) {
	t.Parallel()

	type target struct {
		A   []string `schema:"a"`
		B   []int    `schema:"b"`
		C   string   `schema:"c"`
		Req []string `schema:"req,required"`
		Def string   `schema:"def,default:d"`
	}
	d := NewDecoder()

	var got target
	err := d.DecodeValues(&got,
		[]string{"a", "b", "a", "a", "c", "b", "c", "req", "req"},
		[]string{"1", "2", "3", "4", "first", "5", "last", "", "r"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Without ZeroEmpty an empty value adds no element.
	want := target{A: []string{"1", "3", "4"}, B: []int{2, 5}, C: "last", Req: []string{"r"}, Def: "d"}
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("got %+v, want %+v", got, want)
	}

	// More pairs than the stack holds, so the grouping is allocated.
	var keys, values []string
	for i := range maxInlinePairs * 3 {
		keys = append(keys, "ab"[i%2:i%2+1])
		values = append(values, strconv.Itoa(i))
	}
	keys = append(keys, "req")
	values = append(values, "r")
	got = target{}
	if err = d.DecodeValues(&got, keys, values); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got.A) != maxInlinePairs*3/2 || got.A[0] != "0" || got.A[len(got.A)-1] != strconv.Itoa(maxInlinePairs*3-2) {
		t.Fatalf("grouped values out of order: %v", got.A)
	}
	if len(got.B) != maxInlinePairs*3/2 || got.B[0] != 1 {
		t.Fatalf("grouped values out of order: %v", got.B)
	}

	// A required key given only empty values is still missing, and a key
	// given no pairs at all takes its default.
	got = target{}
	err = d.DecodeValues(&got, []string{"c"}, []string{"x"})
	var multi MultiError
	if !errors.As(err, &multi) || multi["req"] == nil {
		t.Fatalf("expected the missing required key to be reported, got %v", err)
	}
	if got.Def != "d" {
		t.Fatalf("expected the default, got %q", got.Def)
	}
}

// A nested field's default applies only while no key under its struct's prefix
// provides the field. The check looks that up with the prefix and the field's
// name assembled in a buffer, by comparing keys among a few pairs and through
// the hash table among more. A key given with an empty value leaves its field
// zero but still counts as provided, as it does for Decode.
func TestDecodeValuesNestedDefaults(t *testing.T) {
	t.Parallel()

	type inner struct {
		A string `schema:"a,default:da"`
		B string `schema:"b,default:db"`
	}
	type target struct {
		In inner `schema:"in"`
	}
	d := NewDecoder()
	d.IgnoreUnknownKeys(true)
	for _, filler := range []int{0, 2 * maxScanPairs} {
		keys := []string{"in.a"}
		values := []string{""}
		for i := range filler {
			keys = append(keys, "filler"+strconv.Itoa(i))
			values = append(values, "f")
		}
		viaValues, viaMap, errValues, errMap := decodeBoth[target](t, d, keys, values)
		if errValues != nil || errMap != nil {
			t.Fatalf("%d pairs: unexpected errors %v, %v", len(keys), errValues, errMap)
		}
		want := target{In: inner{A: "", B: "db"}}
		if viaValues != want || viaMap != want {
			t.Fatalf("%d pairs: DecodeValues decoded %+v, Decode %+v, want %+v", len(keys), viaValues, viaMap, want)
		}
	}
}

// caseVariants returns every spelling of word, which must be lowercase letters,
// in upper and lower case. That makes 1<<len(word) keys naming one field.
func caseVariants(word string) []string {
	keys := make([]string, 1<<len(word))
	for i := range keys {
		b := []byte(word)
		for j := range b {
			if i>>j&1 == 1 {
				b[j] -= 'a' - 'A'
			}
		}
		keys[i] = string(b)
	}
	return keys
}

// The pairs' keys are the request's, so the table grouping them must not let
// chosen keys pile onto one slot. Keys that differ only in case group apart,
// and a case-folding hash sent them all to the same slot. Each insert then
// probed past every key before it, which is quadratic in their number. Built
// from every case variant of one key, the table keeps every key close to its
// home slot.
func TestPairIndexSpreadsCaseVariants(t *testing.T) {
	t.Parallel()

	keys := caseVariants("abcdefghij")
	n := len(keys)
	values := make([]string, n)
	p := pairIndex{
		keys: keys, values: values,
		table: make([]int32, indexSize(n)), next: make([]int32, n), last: make([]int32, n),
	}
	p.index()
	longest := 0
	for i, key := range keys {
		if !p.first(i) || p.find(key) != i || p.findBytes([]byte(key)) != i {
			t.Fatalf("%q is not a key of its own", key)
		}
		// How far the key sits past the slot its hash names.
		for j, d := pairHash(key)&p.mask, 0; ; j, d = (j+1)&p.mask, d+1 {
			if int(p.table[j]) == i+1 {
				longest = max(longest, d)
				break
			}
		}
	}
	// A seeded hash at half load keeps the longest probe near log n; the
	// case-folding hash put the last variant n-1 slots out.
	if longest > 64 {
		t.Fatalf("a key sits %d slots past its home slot of %d; the keys pile up", longest, len(p.table))
	}
}

// Every case variant of a key names the same field, and each is a key of its
// own. DecodeValues decodes keys in the order they first appear, so the last
// variant sets the field.
func TestDecodeValuesCaseVariants(t *testing.T) {
	t.Parallel()

	type target struct {
		F string `schema:"abcdefgh"`
	}
	keys := caseVariants("abcdefgh")
	values := make([]string, len(keys))
	for i := range values {
		values[i] = strconv.Itoa(i)
	}
	var got target
	if err := NewDecoder().DecodeValues(&got, keys, values); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := values[len(values)-1]; got.F != want {
		t.Fatalf("got %q, want the last variant's value %q", got.F, want)
	}
}

func TestDecodeValuesRejectsMismatchedInput(t *testing.T) {
	t.Parallel()

	d := NewDecoder()
	var s struct {
		A string `schema:"a"`
	}
	if err := d.DecodeValues(&s, []string{"a"}, nil); !errors.Is(err, errValuesLength) {
		t.Fatalf("expected errValuesLength, got %v", err)
	}
	if err := d.DecodeValues(s, []string{"a"}, []string{"x"}); !errors.Is(err, errNotPointerToStruct) {
		t.Fatalf("expected errNotPointerToStruct, got %v", err)
	}
	if err := d.DecodeValues(&s, nil, nil); err != nil {
		t.Fatalf("expected no error for no pairs, got %v", err)
	}
}

// TestDecodeValuesDoesNotAllocate pins that grouping the pairs costs no
// allocation. A struct of scalars decodes without any.
func TestDecodeValuesDoesNotAllocate(t *testing.T) { //nolint:paralleltest // testing.AllocsPerRun panics in a parallel test
	type target struct {
		A string  `schema:"a"`
		B int     `schema:"b"`
		C bool    `schema:"c"`
		D float64 `schema:"d"`
	}
	d := NewDecoder()
	keys := []string{"a", "b", "c", "d", "b", "unknown"}
	values := []string{"x", "1", "true", "2.5", "2", "y"}
	d.IgnoreUnknownKeys(true)
	var s target
	if err := d.DecodeValues(&s, keys, values); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		_ = d.DecodeValues(&s, keys, values) //nolint:errcheck // checked above
	}); allocs != 0 {
		t.Fatalf("DecodeValues allocated %v times per run", allocs)
	}
}

// Keys that name no field are passed over by their length before they are
// parsed. What decodes, and which unknown keys are reported, must stay as it
// was. The keys here are of any length and case, with and without a dot, and
// some are as long as a field's alias give or take a multiple of 64.
func TestDecodeValuesUnknownKeys(t *testing.T) {
	t.Parallel()

	type inner struct {
		Leaf string `schema:"leaf"`
	}
	type target struct {
		Agent string   `schema:"User-Agent"`
		Tags  []string `schema:"x-tags"`
		Long  string   `schema:"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"` // 69 bytes
		In    inner    `schema:"in"`
		Items []inner  `schema:"items"`
	}
	keys := []string{
		"Host", "user-agent", "Accept", "X-TAGS", "Cookie", "x-tags", "in.leaf", "in.none", "items.0.leaf",
		"items.0.none", "a.b", strings.Repeat("b", 69), strings.Repeat("A", 69), strings.Repeat("c", 5), // 69 = 5+64
		"Sec-Fetch-Mode", "",
	}
	values := []string{"h", "ua", "*/*", "t1", "c", "t2", "l", "n", "e", "n", "x", "b", "long", "c", "m", "empty"}
	// Of the keys that differ in case, the later one decodes last.
	want := target{Agent: "ua", Tags: []string{"t2"}, Long: "long", In: inner{Leaf: "l"}, Items: []inner{{Leaf: "e"}}}
	unknown := []string{"Host", "Accept", "Cookie", "in.none", "items.0.none", "a.b", strings.Repeat("b", 69), "ccccc", "Sec-Fetch-Mode", ""}

	d := NewDecoder()
	d.IgnoreUnknownKeys(true)
	m := make(map[string][]string)
	for i, key := range keys {
		m[key] = append(m[key], values[i])
	}
	var got target
	if err := d.DecodeValues(&got, keys, values); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, %v", got, err)
	}

	d = NewDecoder()
	for name, decode := range map[string]func(*target) error{
		"values": func(dst *target) error { return d.DecodeValues(dst, keys, values) },
		"map":    func(dst *target) error { return d.Decode(dst, m) },
	} {
		var dst target
		err := decode(&dst)
		var multi MultiError
		if !errors.As(err, &multi) || len(multi) != len(unknown) {
			t.Fatalf("%s: got %v, want %d unknown keys", name, err, len(unknown))
		}
		for _, key := range unknown {
			if _, ok := multi[key].(UnknownKeyError); !ok {
				t.Fatalf("%s: %q not reported unknown: %v", name, key, err)
			}
		}
	}
}

// Pairs past maxInlinePairs are indexed in a pooled array, or in one of their
// own past maxPooledPairs. Each call groups its own pairs, whatever a call
// before it left in the array, and decodes them without allocating.
func TestDecodeValuesManyPairs(t *testing.T) {
	t.Parallel()

	type target struct {
		A []string `schema:"a"`
		B []string `schema:"b"`
		C string   `schema:"c"`
	}
	for _, n := range []int{maxInlinePairs + 1, 100, maxPooledPairs, maxPooledPairs + 1, 3 * maxPooledPairs} {
		for round := range 3 {
			var keys, values []string
			var want target
			for i := range n {
				v := strconv.Itoa(round*n + i)
				switch i % 3 {
				case 0:
					keys, want.A = append(keys, "a"), append(want.A, v)
				case 1:
					keys, want.B = append(keys, "b"), append(want.B, v)
				default:
					keys, want.C = append(keys, "c"), v
				}
				values = append(values, v)
			}
			var got target
			if err := NewDecoder().DecodeValues(&got, keys, values); err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("%d pairs, round %d: got %v, %v", n, round, got, err)
			}
		}
	}
}

// Indexing pairs past maxInlinePairs, up to maxPooledPairs, allocates nothing.
func TestDecodeValuesManyPairsDoNotAllocate(t *testing.T) { //nolint:paralleltest // testing.AllocsPerRun panics in a parallel test
	type target struct {
		N int    `schema:"n"`
		S string `schema:"s"`
	}
	keys, values := []string{"n", "s"}, []string{"1", "x"}
	for i := len(keys); i < maxPooledPairs; i++ {
		keys, values = append(keys, "u"+strconv.Itoa(i)), append(values, "y")
	}
	d := NewDecoder()
	d.IgnoreUnknownKeys(true)
	var s target
	if err := d.DecodeValues(&s, keys, values); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		_ = d.DecodeValues(&s, keys, values) //nolint:errcheck // checked above
	}); allocs != 0 {
		t.Fatalf("DecodeValues allocated %v times per run for %d pairs", allocs, len(keys))
	}
}

// requireMissing requires err to report exactly the required keys missing.
func requireMissing(t *testing.T, err error, missing ...string) {
	t.Helper()
	var multi MultiError
	if !errors.As(err, &multi) || len(multi) != len(missing) {
		t.Fatalf("expected %v missing, got %v", missing, err)
	}
	for _, key := range missing {
		if !errors.As(multi[key], new(EmptyFieldError)) {
			t.Fatalf("expected %q missing, got %v", key, err)
		}
	}
}

// Files decode in the same pass as the pairs. A file fills a required file
// field, and the defaults and required checks see both.
func TestDecodeValuesFiles(t *testing.T) {
	t.Parallel()

	type upload struct {
		Avatar *multipart.FileHeader   `schema:"avatar,required"`
		Name   string                  `schema:"name,required"`
		Lang   string                  `schema:"lang,default:en"`
		Docs   []*multipart.FileHeader `schema:"docs"`
	}
	avatar, doc := &multipart.FileHeader{Filename: "avatar.png"}, &multipart.FileHeader{Filename: "doc.pdf"}
	files := map[string][]*multipart.FileHeader{"avatar": {avatar}, "docs": {doc}}
	d := NewDecoder()

	var got upload
	if err := d.DecodeValues(&got, []string{"name"}, []string{"john"}, files); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := upload{Avatar: avatar, Name: "john", Lang: "en", Docs: []*multipart.FileHeader{doc}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	var viaMap upload
	if err := d.Decode(&viaMap, map[string][]string{"name": {"john"}}, files); err != nil || !reflect.DeepEqual(viaMap, want) {
		t.Fatalf("Decode decoded %+v, %v", viaMap, err)
	}

	requireMissing(t, d.DecodeValues(&upload{}, []string{"name"}, []string{"john"}), "avatar")
	requireMissing(t, d.DecodeValues(&upload{}, nil, nil, files), "name")

	// The file does not hide the empty value of the later of two names.
	z := NewDecoder()
	z.ZeroEmpty(true)
	for range 50 {
		requireMissing(t, z.DecodeValues(&upload{}, []string{"Name", "name"}, []string{"john", ""}, files), "name")
	}
}

// files is a map, so its keys decode in sorted order, each as Decode decodes
// it. Of the keys that name one file field the last wins, for a slice as well.
func TestDecodeValuesFileKeysOrder(t *testing.T) {
	t.Parallel()

	type user struct {
		Avatar *multipart.FileHeader `schema:"avatar"`
	}
	type target struct {
		Avatar *multipart.FileHeader   `schema:"avatar"`
		User   user                    `schema:"user"`
		Docs   []*multipart.FileHeader `schema:"docs"`
	}
	h := func(name string) *multipart.FileHeader { return &multipart.FileHeader{Filename: name} }
	first, second, upper, d1, d2, d3, u1, u2 := h("first"), h("second"), h("upper"), h("d1"), h("d2"), h("d3"), h("u1"), h("u2")
	files := map[string][]*multipart.FileHeader{
		"avatar": {first, second}, "Avatar": {upper},
		"docs": {d1, d2}, "Docs": {d3},
		"user.avatar": {u1}, "User.Avatar": {u2},
	}
	// The last key in sorted order wins: a single field takes its first header,
	// as FormFile does, and a slice its headers, replacing an earlier key's.
	want := target{Avatar: first, User: user{Avatar: u1}, Docs: []*multipart.FileHeader{d1, d2}}
	d := NewDecoder()
	for range 50 {
		var got target
		if err := d.DecodeValues(&got, nil, nil, files); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	}
}

// Files and pairs past maxScanPairs go through the hashed index.
func TestDecodeValuesFilesManyPairs(t *testing.T) {
	t.Parallel()

	type target struct {
		Avatar *multipart.FileHeader `schema:"avatar"`
		Name   string                `schema:"name"`
		Tags   []string              `schema:"tags"`
	}
	file := &multipart.FileHeader{Filename: "a.png"}
	keys, values := []string{"name"}, []string{"tom"}
	for i := range maxScanPairs {
		keys, values = append(keys, "tags"), append(values, strconv.Itoa(i))
	}
	var got target
	if err := NewDecoder().DecodeValues(&got, keys, values, map[string][]*multipart.FileHeader{"avatar": {file}}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Avatar != file || got.Name != "tom" || len(got.Tags) != maxScanPairs {
		t.Fatalf("got %+v", got)
	}
}

// Files and pairs past what DecodeValues lays out on its stack for them.
func TestDecodeValuesFilesPastInlinePairs(t *testing.T) {
	t.Parallel()

	type target struct {
		Avatar *multipart.FileHeader `schema:"avatar"`
		Tags   []string              `schema:"tags"`
	}
	file := &multipart.FileHeader{Filename: "a.png"}
	var keys, values []string
	for i := range maxInlineFilePairs + 1 {
		keys, values = append(keys, "tags"), append(values, strconv.Itoa(i))
	}
	var got target
	if err := NewDecoder().DecodeValues(&got, keys, values, map[string][]*multipart.FileHeader{"avatar": {file}}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Avatar != file || !reflect.DeepEqual(got.Tags, values) {
		t.Fatalf("got %+v", got)
	}
}

// A text value never fills a file field, and a file's key replaces the values
// under it, as in Decode. A file of another spelling decodes before the pairs,
// so it cannot zero a text field a pair sets.
func TestDecodeValuesPairAndFile(t *testing.T) {
	t.Parallel()

	type target struct {
		Avatar *multipart.FileHeader `schema:"avatar"`
		Note   string                `schema:"note"`
		Name   string                `schema:"name"`
	}
	file := &multipart.FileHeader{Filename: "a.png"}
	files := map[string][]*multipart.FileHeader{"avatar": {file}, "note": {file}, "Name": {file}}
	keys, values := []string{"avatar", "note", "name"}, []string{"text", "hi", "john"}
	for _, zero := range []bool{false, true} {
		d := NewDecoder()
		d.ZeroEmpty(zero)
		for range 50 {
			var got target
			if err := d.DecodeValues(&got, keys, values, files); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if want := (target{Avatar: file, Name: "john"}); got != want {
				t.Fatalf("ZeroEmpty %v: got %+v, want %+v", zero, got, want)
			}
		}
		var viaMap target
		src := map[string][]string{"avatar": {"text"}, "note": {"hi"}}
		if err := d.Decode(&viaMap, src, map[string][]*multipart.FileHeader{"avatar": {file}, "note": {file}}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if want := (target{Avatar: file}); viaMap != want {
			t.Fatalf("ZeroEmpty %v: Decode decoded %+v, want %+v", zero, viaMap, want)
		}
	}
}

// A file reaches a promoted field through an unexported embedded pointer that
// is set, at any depth the keys walk.
func TestDecodeValuesFilesThroughUnexportedEmbeddedPointer(t *testing.T) {
	t.Parallel()

	type upload struct {
		Avatar *multipart.FileHeader `schema:"avatar"`
		Count  int                   `schema:"count"`
	}
	type elem struct{ *upload }
	out := struct {
		*upload
		Profile elem   `schema:"profile"`
		Items   []elem `schema:"items"`
	}{upload: &upload{}, Profile: elem{&upload{}}, Items: []elem{{&upload{}}, {&upload{}}}}
	a, p, i := &multipart.FileHeader{Filename: "a"}, &multipart.FileHeader{Filename: "p"}, &multipart.FileHeader{Filename: "i"}
	files := map[string][]*multipart.FileHeader{"avatar": {a}, "profile.avatar": {p}, "items.1.avatar": {i}}
	if err := NewDecoder().DecodeValues(&out, []string{"count"}, []string{"3"}, files); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Avatar != a || out.Count != 3 || out.Profile.Avatar != p || out.Items[0].Avatar != nil || out.Items[1].Avatar != i {
		t.Fatalf("unexpected result %+v", out)
	}
}

func BenchmarkDecodeValues(b *testing.B) {
	type target struct {
		Name  string   `schema:"name"`
		Hobby []string `schema:"hobby"`
		ID    int      `schema:"id"`
	}
	keys := []string{"id", "name", "hobby", "hobby"}
	values := []string{"1", "tom", "basketball", "football"}
	m := map[string][]string{"id": {"1"}, "name": {"tom"}, "hobby": {"basketball", "football"}}
	d := NewDecoder()
	var s target

	b.Run("values", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = d.DecodeValues(&s, keys, values) //nolint:errcheck // benchmark
		}
	})
	b.Run("map", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = d.Decode(&s, m) //nolint:errcheck // benchmark
		}
	})
	var u struct {
		Avatar *multipart.FileHeader `schema:"avatar"`
		Name   string                `schema:"name"`
		Hobby  []string              `schema:"hobby"`
		ID     int                   `schema:"id"`
	}
	files := map[string][]*multipart.FileHeader{"avatar": {{Filename: "a.png"}}}
	b.Run("files", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = d.DecodeValues(&u, keys, values, files) //nolint:errcheck // benchmark
		}
	})
	// Fiber's binder setup: required fields, a key in another case, an unknown key.
	var r struct {
		Name  string `schema:"name,required"`
		Email string `schema:"email,required"`
		Addr  struct {
			City string `schema:"city,required"`
		} `schema:"addr"`
		Age int `schema:"age"`
	}
	fiber := NewDecoder()
	fiber.ZeroEmpty(true)
	fiber.IgnoreUnknownKeys(true)
	rKeys := []string{"name", "Email", "age", "addr.city", "extra"}
	rValues := []string{"tom", "t@x.io", "42", "Berlin", "x"}
	b.Run("required", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = fiber.DecodeValues(&r, rKeys, rValues) //nolint:errcheck // benchmark
		}
	})
}

// TestDecodeStackStateDoesNotAllocate pins that what a decode keeps from key to
// key stays on the stack, for both Decode and DecodeValues. That state is the
// required-key bitset and the slice growth tracker. A struct with required keys
// and an indexed slice that needs no growing decodes without allocating.
func TestDecodeStackStateDoesNotAllocate(t *testing.T) { //nolint:paralleltest // testing.AllocsPerRun panics in a parallel test
	type item struct {
		A string `schema:"a"`
	}
	type target struct {
		Req   string `schema:"req,required"`
		Items []item `schema:"items"`
	}
	d := NewDecoder()
	keys := []string{"req", "items.0.a", "items.1.a"}
	values := []string{"x", "y", "z"}
	m := map[string][]string{"req": {"x"}, "items.0.a": {"y"}, "items.1.a": {"z"}}
	s := target{Items: make([]item, 2)}

	if err := d.DecodeValues(&s, keys, values); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := d.Decode(&s, m); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if s.Req != "x" || s.Items[0].A != "y" || s.Items[1].A != "z" {
		t.Fatalf("unexpected result %+v", s)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		_ = d.DecodeValues(&s, keys, values) //nolint:errcheck // checked above
	}); allocs != 0 {
		t.Fatalf("DecodeValues allocated %v times per run", allocs)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		_ = d.Decode(&s, m) //nolint:errcheck // checked above
	}); allocs != 0 {
		t.Fatalf("Decode allocated %v times per run", allocs)
	}
}
