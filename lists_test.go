package schema

import (
	"mime/multipart"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/gofiber/utils/v2"
)

// A struct keeps a list from the first key that goes through it, once for each way to spell it,
// and no more than maxKeptLists. The names that a client makes up give way, and so do those that
// lead through many structs, as they do not end if one leads back to itself.
func TestStructsKeepTheirLists(t *testing.T) {
	t.Parallel()

	type row struct {
		Name string    `schema:"name"`
		Kids []TailEmb `schema:"kids"`
	}
	type form struct {
		A, B, C, D, E, F, G, H, I []row
		Whole                     []plainText
		Sub                       struct{ A, B, C, D []row }
		Tag                       []row `schema:"tag"`
		Next                      *form
		Ptr                       *[]row
	}
	for name, tt := range map[string]struct {
		keys       string
		exact      bool
		root, elem string // the names that the form and a row keep
	}{
		"several rows":              {keys: "a.0.name a.1.name A.1.name a.12.name", root: "a. A."},
		"no field":                  {keys: "a.0.nosuch b.1.name.x sub.a.0. c.0.kids.1.nosuch", root: "a. b. sub.a. c.", elem: "kids."},
		"the element itself":        {keys: "a.0 whole.0 whole.1 whole.0.v whole.2.", root: "a. whole."},
		"no list":                   {keys: "a.x.name a.-1.name a.1001.name a nosuch.0.name"},
		"odd spellings":             {keys: "a.01.name A.+1.NAME sub.A.0.name sUB.a.0.name", root: "a. A. sub.A. sUB.a."},
		"spellings that it refuses": {keys: "Tag.0.name TAG.0.name tag.01.name tag.0.NAME tag.1.nosuch tag.1.name", exact: true, root: "tag."},
		"as declared in an odd one": {keys: "a.0.KIDS.0.x a.0.Kids.0.x a.0.kIds.0.x a.0.kiDs.0.x a.0.kidS.0.x a.0.KIds.0.x a.0.kiDS.0.x a.0.KiDs.0.x sUb.a.0.kids.0.x", root: "a. sUb.a.", elem: "kids. Kids. kIds. kiDs. kidS. KIds. kiDS. KiDs."},
		"a pointer to a list":       {keys: "ptr.0.name PTR.0.name next.ptr.1.name NEXT.ptr.0.name", root: "ptr. PTR. next.ptr. NEXT.ptr."},
		"too many":                  {keys: "a.0.name b.0.name c.0.name d.0.name e.0.name f.0.name g.0.name h.0.name i.0.name sub.a.0.name", root: "a. b. c. d. e. f. g. h."},
		"too many made up":          {keys: "sUb.a.0.name suB.a.0.name sUB.a.0.name SUb.a.0.name SuB.a.0.name SUB.a.0.name sub.a.0.name a.0.name A.0.name SUB.A.0.name b.0.name", root: "A. b. sUB.a. SUb.a. SuB.a. SUB.a. sub.a. a."},
		"too many mixed":            {keys: "Sub.a.0.name sub.A.0.name Sub.b.0.name sub.B.0.name Sub.c.0.name sub.C.0.name Sub.d.0.name sub.D.0.name Sub.A.0.name sub.a.0.name next.sub.A.0.name", root: "Sub.A. sub.a. Sub.b. sub.B. Sub.c. sub.C. Sub.d. sub.D."},
		"too many deep down":        {keys: "next.next.next.a.0.name next.next.next.b.0.name next.next.next.c.0.name next.next.next.d.0.name next.next.next.e.0.name next.next.next.f.0.name next.next.next.next.a.0.name next.next.next.next.next.a.0.name next.next.next.g.0.name next.next.a.0.name a.0.name", root: "next.next.a. a. next.next.next.c. next.next.next.d. next.next.next.e. next.next.next.f. next.next.next.next.a. next.next.next.next.next.a."},
	} {
		d := NewDecoder()
		d.IgnoreUnknownKeys(true)
		d.ExactNames(tt.exact)
		for range 2 {
			for key := range strings.FieldsSeq(tt.keys) {
				sent := []byte(key)
				_ = d.DecodeValues(new(form), []string{utils.UnsafeString(sent)}, []string{"1"}) //nolint:errcheck // some are refused
				clear(sent)                                                                      // as callers do that reuse the memory of their keys
			}
		}
		for typ, want := range map[reflect.Type]string{reflect.TypeFor[form](): tt.root, reflect.TypeFor[row](): tt.elem} {
			if got := keptNames(d, typ); got != want {
				t.Errorf("%s: %v keeps %q, want %q", name, typ, got, want)
			}
		}
		// Another call can have kept the list, or taken the last place, since one looked.
		if info := d.cache.get(reflect.TypeFor[form]()); len(info.keptLists()) == maxKeptLists {
			l := info.keptLists()[1]
			before := info.lists.Load()
			info.keepList(l.name, &l.part, l.elem, false)
			info.keepList("another.", &l.part, l.elem, false)
			if info.lists.Load() != before {
				t.Errorf("%s: the form keeps %q at last", name, keptNames(d, info.typ))
			}
		}
	}
}

// keptNames returns the names of the lists that the struct type typ keeps in d.
func keptNames(d *Decoder, typ reflect.Type) string {
	var names []string
	for _, l := range d.cache.get(typ).keptLists() {
		names = append(names, l.name)
	}
	return strings.Join(names, " ")
}

// The rows of a request leave nothing in a decoder that has seen the list before, however many
// there are and whatever they name. What a key names below a row is parsed once, for all of them.
func TestRowsLeaveNothingInTheDecoder(t *testing.T) {
	t.Parallel()

	d, typ := NewDecoder(), reflect.TypeFor[roomForm]()
	d.IgnoreUnknownKeys(true)
	var first string
	for _, rows := range []int{2, 300} {
		keys := keysOfRows("rows.#.n rows.#.tags rows.#.attrs.a# rows.#.nosuch# rows.#.box.nosuch# rows.#.links.3.n rows.#.links.2.rows.1.box.n rows.#.sub.rows.0.labels.# rows.#.sub.rows.0.sub.n links.#.lists.# texts.#", upTo(rows)...)
		values, files := slices.Repeat([]string{"1"}, len(keys)), map[string][]*multipart.FileHeader{}
		for _, key := range keysOfRows("rows.#.file rows.#.sub.rows.0.file", upTo(rows)...) {
			files[key] = []*multipart.FileHeader{{}}
		}
		var got, mapped roomForm
		if err := d.DecodeValues(&got, keys, values, files); err != nil {
			t.Fatal(err)
		}
		if err := d.Decode(&mapped, pairsMap(keys, values), files); err != nil || !reflect.DeepEqual(got, mapped) || len(got.Rows) != rows {
			t.Fatalf("got %d rows, and %d from a map with error %v", len(got.Rows), len(mapped.Rows), err)
		}
		kept := slices.Sorted(slices.Values(cachedPathKeys(&d.cache.get(typ).paths)))
		if all := keptNames(d, typ) + " | " + strings.Join(kept, " "); first == "" {
			first = all
		} else if all != first {
			t.Errorf("the decoder keeps %s after %d rows, and %s before", all, rows, first)
		}
	}
}
