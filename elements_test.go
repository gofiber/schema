package schema

import (
	"errors"
	"mime/multipart"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// A required field of a struct in a slice is required of each element that a
// key names, and only the keys below that element provide it. An element no
// key names, one an index above leaves in between, is not checked.
func TestRequiredInSliceElements(t *testing.T) {
	t.Parallel()

	type item struct {
		SKU string `schema:"sku,required"`
		Qty int    `schema:"qty"`
	}
	type order struct {
		Note   string    `schema:"note"`
		Items  []item    `schema:"items"`
		Extras []*item   `schema:"extras"`
		Gifts  *[]item   `schema:"gifts"`
		Links  []TextURL `schema:"links"`
		Ship   struct {
			Items []item `schema:"items"`
		} `schema:"ship"`
		Next *order `schema:"next"`
	}
	tests := []struct {
		name    string
		pairs   string
		missing []string
	}{
		{name: "no element", pairs: "note=x"},
		{name: "provided", pairs: "items.0.sku=a&items.0.qty=2&items.1.sku=b"},
		{name: "provided in another spelling", pairs: "ITEMS.00.SKU=a&items.0.qty=2"},
		{name: "missing", pairs: "items.0.qty=2", missing: []string{"items.0.sku"}},
		{name: "missing in one element", pairs: "items.0.sku=a&items.1.qty=2", missing: []string{"items.1.sku"}},
		{name: "missing in an element spelled otherwise", pairs: "items.0.sku=a&ITEMS.01.QTY=2", missing: []string{"items.1.sku"}},
		{name: "provided to another slice", pairs: "items.0.sku=a&ship.items.0.qty=2", missing: []string{"ship.items.0.sku"}},
		{name: "empty", pairs: "items.0.sku=", missing: []string{"items.0.sku"}},
		{name: "empty and qty", pairs: "items.0.sku=&items.0.qty=", missing: []string{"items.0.sku"}},
		{name: "bare element", pairs: "items.0=", missing: []string{"items.0.sku"}},
		{name: "elements no key names", pairs: "items.2.sku=a"},
		{name: "a row left out", pairs: "items.0.sku=a&items.2.sku=b"},
		{name: "pointer element", pairs: "extras.1.qty=2", missing: []string{"extras.1.sku"}},
		{name: "nil pointer elements", pairs: "extras.1.sku=a"},
		{name: "pointer to a slice", pairs: "gifts.1.qty=2", missing: []string{"gifts.1.sku"}},
		{name: "slice behind a pointer", pairs: "next.next.items.0.qty=2", missing: []string{"next.next.items.0.sku"}},
		{name: "element decoded whole", pairs: "links.0=https://example.org&items.0.sku=a"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			keys, values := splitPairs(tc.pairs)
			for _, zeroEmpty := range []bool{false, true} {
				d := NewDecoder()
				d.ZeroEmpty(zeroEmpty)
				for _, err := range []error{d.Decode(&order{}, pairsMap(keys, values)), d.DecodeValues(&order{}, keys, values)} {
					if len(tc.missing) > 0 {
						requireMissing(t, err, tc.missing...)
					} else if err != nil {
						t.Fatalf("ZeroEmpty %v: unexpected error: %v", zeroEmpty, err)
					}
				}
			}
		})
	}

	// With ZeroEmpty the key decoded last decides, as for a field of the destination.
	d := NewDecoder()
	d.ZeroEmpty(true)
	var got order
	requireMissing(t, d.DecodeValues(&got, []string{"items.0.sku", "ITEMS.0.sku"}, []string{"a", ""}), "items.0.sku")
	if err := d.DecodeValues(&got, []string{"ITEMS.0.sku", "items.0.sku"}, []string{"", "a"}); err != nil || got.Items[0].SKU != "a" {
		t.Fatalf("decoded %+v, %v", got, err)
	}
	// Without it an empty value leaves the field as it is.
	d = NewDecoder()
	got = order{}
	if err := d.DecodeValues(&got, []string{"items.0.sku", "ITEMS.0.sku"}, []string{"a", ""}); err != nil || got.Items[0].SKU != "a" {
		t.Fatalf("decoded %+v, %v", got, err)
	}
}

// An element's required keys are those its struct has as a destination: of
// promoted fields, of the structs it holds, and of its slices, maps and files,
// each provided by the keys that provide it there.
func TestRequiredInSliceElementsMatchesDestination(t *testing.T) {
	t.Parallel()

	type Maker struct {
		Country string `schema:"country,required"`
	}
	type part struct {
		Name string `schema:"name,required"`
	}
	type item struct {
		Maker
		Box struct {
			Width int `schema:"width,required"`
		} `schema:"box"`
		Parts  []part                `schema:"parts,required"`
		Tags   map[string]string     `schema:"tags,required"`
		Manual *multipart.FileHeader `schema:"manual,required"`
		Token  string                `schema:"token,required"`
	}
	type order struct {
		Items []item `schema:"items"`
	}
	manual := []*multipart.FileHeader{{Filename: "manual.pdf"}}
	tests := []struct {
		name    string
		pairs   string
		file    string
		exact   bool
		missing []string // in an element and in the destination, where "parts.1.name" is an element's too
	}{
		{name: "provided", pairs: "country=x&box.width=1&parts.0.name=n&tags.k=v&token=t", file: "manual"},
		{name: "provided in other spellings", pairs: "Maker.Country=x&BOX.WIDTH=1&Parts.00.Name=n&TAGS.k=v&TOKEN=t", file: "Manual"},
		{name: "promoted field", pairs: "box.width=1&parts.0.name=n&tags.k=v&token=t", file: "manual", missing: []string{"Maker.country"}},
		{name: "field of a struct", pairs: "country=x&parts.0.name=n&tags.k=v&token=t", file: "manual", missing: []string{"box.width"}},
		{name: "slice", pairs: "country=x&box.width=1&tags.k=v&token=t", file: "manual", missing: []string{"parts"}},
		{name: "element of the slice", pairs: "country=x&box.width=1&parts.0.name=n&parts.1=&tags.k=v&token=t", file: "manual", missing: []string{"parts.1.name"}},
		{name: "map", pairs: "country=x&box.width=1&parts.0.name=n&tags.k=&token=t", file: "manual", missing: []string{"tags"}},
		{name: "file", pairs: "country=x&box.width=1&parts.0.name=n&tags.k=v&token=t&manual=text", missing: []string{"manual"}},
		{name: "exact names", pairs: "country=x&box.width=1&parts.0.name=n&tags.k=v&token=t", file: "manual", exact: true},
		{name: "exact names refuse other spellings", pairs: "country=x&box.width=1&parts.0.name=n&tags.k=v&TOKEN=t", file: "manual", exact: true, missing: []string{"token"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			d := NewDecoder()
			d.ExactNames(tc.exact)
			d.IgnoreUnknownKeys(tc.exact) // the spellings ExactNames refuses are unknown keys
			keys, values := splitPairs(tc.pairs)
			files := map[string][]*multipart.FileHeader{}
			if tc.file != "" {
				files[tc.file] = manual
			}
			requireMissingOrNone := func(err error, prefix string) {
				t.Helper()
				if len(tc.missing) == 0 {
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}
					return
				}
				missing := make([]string, len(tc.missing))
				for i, key := range tc.missing {
					missing[i] = prefix + key
				}
				requireMissing(t, err, missing...)
			}
			requireMissingOrNone(d.Decode(&item{}, pairsMap(keys, values), files), "")
			requireMissingOrNone(d.DecodeValues(&item{}, keys, values, files), "")

			// The same keys below an element, after one that provides all.
			const prefix = "items.1."
			keys, values = splitPairs("items.0.country=x&items.0.box.width=1&items.0.parts.0.name=n&items.0.tags.k=v&items.0.token=t&" +
				prefix + strings.ReplaceAll(tc.pairs, "&", "&"+prefix))
			files = map[string][]*multipart.FileHeader{"items.0.manual": manual}
			if tc.file != "" {
				files[prefix+tc.file] = manual
			}
			requireMissingOrNone(d.Decode(&order{}, pairsMap(keys, values), files), prefix)
			requireMissingOrNone(d.DecodeValues(&order{}, keys, values, files), prefix)
		})
	}

	// Under ExactNames an untagged field and one tagged with its Go name are
	// two fields, each required of an element as of the destination.
	type twins struct {
		Token string `schema:",required"`
		Other string `schema:"Token,required"`
	}
	type twinOrder struct {
		Items []twins `schema:"items"`
	}
	d := NewDecoder()
	d.ExactNames(true)
	for _, pairs := range []string{"items.0.token=t", "items.0.Token=o"} {
		keys, values := splitPairs(pairs)
		requireMissing(t, d.Decode(&twinOrder{}, pairsMap(keys, values)), "items.0.Token")
		requireMissing(t, d.DecodeValues(&twinOrder{}, keys, values), "items.0.Token")
	}
	var got twinOrder
	keys, values := splitPairs("items.0.token=t&items.0.Token=o")
	if err := d.DecodeValues(&got, keys, values); err != nil || got.Items[0] != (twins{Token: "t", Other: "o"}) {
		t.Fatalf("decoded %+v, %v", got, err)
	}
}

// A required slice of an element's own struct would require an element of it
// in turn, without end, so it is not required of an element, nor is one that
// leads back to it through another struct's. The destination still requires
// it.
func TestRequiredInSliceElementsLeadingBack(t *testing.T) {
	t.Parallel()

	type tree struct {
		Name string `schema:"name,required"`
		Kids []tree `schema:"kids,required"`
	}
	type b struct {
		ID string `schema:"id,required"`
		As []struct {
			ID string `schema:"id,required"`
			Bs []b    `schema:"bs,required"`
		} `schema:"as,required"`
	}
	d := NewDecoder()
	for _, tc := range []struct {
		dst     any
		pairs   string
		missing []string
	}{
		{dst: &tree{}, pairs: "name=a&kids.0.name=b"},
		{dst: &tree{}, pairs: "name=a&kids.0.name=b&kids.0.kids.0.name=c"},
		{dst: &tree{}, pairs: "name=a", missing: []string{"kids"}},
		{dst: &tree{}, pairs: "name=a&kids.0.kids.0.name=c", missing: []string{"kids.0.name"}},
		{dst: &b{}, pairs: "id=1&as.0.id=2"},
		{dst: &b{}, pairs: "id=1&as.0.id=2&as.0.bs.0.id=3"},
		{dst: &b{}, pairs: "id=1&as.0.bs.0.id=3", missing: []string{"as.0.id"}},
		{dst: &b{}, pairs: "id=1&as.0.id=2&as.0.bs.0.as.0.id=4", missing: []string{"as.0.bs.0.id"}},
	} {
		keys, values := splitPairs(tc.pairs)
		for _, err := range []error{d.Decode(tc.dst, pairsMap(keys, values)), d.DecodeValues(tc.dst, keys, values)} {
			if len(tc.missing) > 0 {
				requireMissing(t, err, tc.missing...)
			} else if err != nil {
				t.Fatalf("%T %s: unexpected error: %v", tc.dst, tc.pairs, err)
			}
		}
	}
}

// What a call records of the elements that keys name counts toward its budget,
// and so do the required keys it reports missing for them.
func TestRequiredInSliceElementsCountTowardBudget(t *testing.T) {
	t.Parallel()

	// Elements of more required keys than one word of a bitset holds, and
	// more of them missing than a budget takes errors.
	const required = 70
	fields := make([]reflect.StructField, 0, required)
	for i := range required {
		fields = append(fields, reflect.StructField{
			Name: "F" + strconv.Itoa(i),
			Type: reflect.TypeFor[bool](),
			Tag:  reflect.StructTag(`schema:"f` + strconv.Itoa(i) + `,required"`),
		})
	}
	typ := reflect.StructOf([]reflect.StructField{{Name: "Items", Type: reflect.SliceOf(reflect.StructOf(fields)), Tag: `schema:"items"`}})
	keys, values := make([]string, maxParserIndex+1), make([]string, maxParserIndex+1)
	for i := range keys {
		keys[i] = "items." + strconv.Itoa(maxParserIndex-i)
	}
	d := NewDecoder()
	var multi MultiError
	if err := d.DecodeValues(reflect.New(typ).Interface(), keys, values); !errors.As(err, &multi) {
		t.Fatalf("got %v, want the required keys of the elements missing", err)
	}
	if n := len(multi); n < maxAllocBytes/512 || n >= required*len(keys) {
		t.Fatalf("%d of %d required keys reported missing, want what the budget takes", n, required*len(keys))
	}
	for key, err := range multi {
		if !errors.As(err, new(EmptyFieldError)) {
			t.Fatalf("%s: got %v, want it missing", key, err)
		}
	}
	// One missing past 64 is reported, and nothing once all are provided.
	keys, values = keys[:0], values[:0]
	for i := range 2 {
		for j := range required {
			if i == 1 && j == required-1 {
				continue
			}
			keys, values = append(keys, "items."+strconv.Itoa(i)+".f"+strconv.Itoa(j)), append(values, "true")
		}
	}
	requireMissing(t, d.DecodeValues(reflect.New(typ).Interface(), keys, values), "items.1.f"+strconv.Itoa(required-1))
	keys, values = append(keys, "items.1.f"+strconv.Itoa(required-1)), append(values, "true")
	if err := d.DecodeValues(reflect.New(typ).Interface(), keys, values); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// The elements themselves leave room for twice these, but not with their records.
	type node struct {
		Name string `schema:"name,required"`
		Kids []node `schema:"kids"`
	}
	slices := maxAllocBytes / ((maxParserIndex + 1) * int(reflect.TypeFor[node]().Size())) / 2
	keys, values = keys[:0], values[:0]
	for i := range slices {
		keys, values = append(keys, "kids."+strconv.Itoa(i)+".name"), append(values, "x")
		for j := maxParserIndex; j >= 0; j-- {
			keys, values = append(keys, "kids."+strconv.Itoa(i)+".kids."+strconv.Itoa(j)+".name"), append(values, "x")
		}
	}
	err := d.DecodeValues(&node{}, keys, values)
	if !errors.As(err, &multi) || multi[keys[0]] != nil || !errors.Is(multi[keys[len(keys)-1]], errAllocLimit) {
		t.Fatalf("got %v, want the last key past the budget", err)
	}
}

// A type with no required field in its slices' elements records nothing, and
// one that has some records the elements of a form without allocating per
// element.
func TestRequiredInSliceElementsAllocations(t *testing.T) { //nolint:paralleltest // testing.AllocsPerRun panics in a parallel test
	type line struct {
		SKU string `schema:"sku,required"`
		Qty int    `schema:"qty,required"`
	}
	type plainLine struct {
		SKU string `schema:"sku"`
		Qty int    `schema:"qty"`
	}
	type order struct {
		Lines []line `schema:"lines"`
	}
	type plainOrder struct {
		Lines []plainLine `schema:"lines"`
	}
	keys, values := splitPairs("lines.0.sku=a&lines.0.qty=1&lines.1.sku=b&lines.1.qty=2&lines.2.sku=c&lines.2.qty=3")
	d := NewDecoder()
	plain := testing.AllocsPerRun(100, func() {
		var o plainOrder
		if err := d.DecodeValues(&o, keys, values); err != nil {
			t.Fatal(err)
		}
	})
	checked := testing.AllocsPerRun(100, func() {
		var o order
		if err := d.DecodeValues(&o, keys, values); err != nil {
			t.Fatal(err)
		}
	})
	if checked > plain+1 {
		t.Fatalf("%v allocations with required fields in the elements, %v without: want at most one more", checked, plain)
	}
}

// An element is told apart, and named in errors, by the indexes of the fields
// and the elements on its way, which can each take more than a byte.
func TestRequiredInSliceElementsOfWideStructs(t *testing.T) {
	t.Parallel()

	wide := func(n int, last reflect.StructField) reflect.Type {
		fields := make([]reflect.StructField, 0, n+1)
		for i := range n {
			fields = append(fields, reflect.StructField{Name: "F" + strconv.Itoa(i), Type: reflect.TypeFor[string](), Tag: reflect.StructTag(`schema:"f` + strconv.Itoa(i) + `"`)})
		}
		return reflect.StructOf(append(fields, last))
	}
	elem := wide(200, reflect.StructField{Name: "Code", Type: reflect.TypeFor[string](), Tag: `schema:"code,required"`})
	typ := wide(300, reflect.StructField{Name: "Items", Type: reflect.SliceOf(elem), Tag: `schema:"items"`})
	d := NewDecoder()
	keys, values := splitPairs("items.5.code=a&items.500.f1=x&ITEMS.0500.F2=y&items.700.code=b&items.700.f3=z")
	for _, err := range []error{d.Decode(reflect.New(typ).Interface(), pairsMap(keys, values)), d.DecodeValues(reflect.New(typ).Interface(), keys, values)} {
		requireMissing(t, err, "items.500.code")
	}
}

// A slice promoted from an embedded struct, or through an embedded pointer, is
// one slice whichever spelling names it, and errors name its elements through
// the embedded struct, as the destination's required keys name promoted fields.
func TestRequiredInPromotedSliceElements(t *testing.T) {
	t.Parallel()

	type item struct {
		SKU string `schema:"sku,required"`
		Qty int    `schema:"qty"`
	}
	type Extras struct {
		Items []item `schema:"items"`
	}
	type Ptr struct {
		Others []item `schema:"others"`
	}
	type order struct {
		Extras
		*Ptr
	}
	d := NewDecoder()
	for _, tc := range []struct {
		pairs   string
		missing []string
	}{
		{pairs: "items.0.qty=1&Extras.items.0.sku=a"},
		{pairs: "items.0.qty=1&EXTRAS.ITEMS.01.QTY=2", missing: []string{"Extras.items.0.sku", "Extras.items.1.sku"}},
		{pairs: "others.0.qty=1&Ptr.others.0.sku=a"},
		{pairs: "Ptr.others.2.qty=1&items.0.sku=a", missing: []string{"Ptr.others.2.sku"}},
	} {
		keys, values := splitPairs(tc.pairs)
		for _, err := range []error{d.Decode(&order{}, pairsMap(keys, values)), d.DecodeValues(&order{}, keys, values)} {
			if len(tc.missing) > 0 {
				requireMissing(t, err, tc.missing...)
			} else if err != nil {
				t.Fatalf("%s: unexpected error: %v", tc.pairs, err)
			}
		}
	}
}

// A key whose index decode refuses, past MaxSize, names no element, so it
// reports its index alone and no required field of an element it never made.
func TestRequiredInSliceElementsPastMaxSize(t *testing.T) {
	t.Parallel()
	type line struct {
		Sku string `schema:"sku,required"`
		Qty int    `schema:"qty"`
	}
	type order struct {
		Lines []line `schema:"lines"`
	}
	d := NewDecoder()
	d.MaxSize(5)
	var o order
	err := d.Decode(&o, map[string][]string{"lines.50.qty": {"1"}})
	var errs MultiError
	if !errors.As(err, &errs) || len(errs) != 1 || errs["lines.50.qty"] == nil {
		t.Fatalf("got %v, want the index error of lines.50.qty alone", err)
	}
}

// What the defaults walk allocates counts toward the budget that the required
// keys reported missing for slice elements may take. After a walk the budget
// refused there is no room left for them, so the call returns the walk's error
// alone.
func TestRequiredInSliceElementsCountAfterDefaultsWalk(t *testing.T) {
	t.Parallel()
	type item struct {
		SKU string `schema:"sku,required"`
		Qty int    `schema:"qty"`
	}
	type node struct {
		L, R  *node
		Name  string
		Tags  []string `schema:"tags,default:a|b|c|d|e|f|g|h|i|j|k|l|m|n|o|p|q|r|s|t|u|v|w|x|y|z"`
		Items []item   `schema:"items"`
	}
	// Each key makes one node more, and the walk a slice of 26 strings in each:
	// twice as many nodes as the budget has room to default.
	tags := 26 * int(reflect.TypeFor[string]().Size())
	n := 2 * maxAllocBytes / (tags + int(reflect.TypeFor[node]().Size()))
	keys, values := make([]string, 0, n+1), make([]string, 0, n+1)
	keys, values = append(keys, "items.0.qty"), append(values, "1")
	for i := range n {
		var key []byte
		for j := i + 2; j > 1; j >>= 1 {
			key = append(key, "lr"[j&1], '.')
		}
		keys, values = append(keys, string(key)+"name"), append(values, "x")
	}
	err := NewDecoder().DecodeValues(&node{}, keys, values)
	if want := (MultiError{"default-Tags": errAllocLimit}); !reflect.DeepEqual(err, want) {
		t.Fatalf("got %v, want %v", err, want)
	}

	// With room left, the element's missing key is reported.
	requireMissing(t, NewDecoder().DecodeValues(&node{}, keys[:1], values[:1]), "items.0.sku")
}
