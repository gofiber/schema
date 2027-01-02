package schema

import (
	"errors"
	"math/rand/v2"
	"mime/multipart"
	"net"
	"reflect"
	"slices"
	"testing"
	"time"
)

// Not parallel, as AllocsPerRun cannot be.
func TestDecoderKeyType(t *testing.T) {
	type item struct {
		Name string   `schema:"name"`
		Tags []string `schema:"tags"`
	}
	type Embedded struct {
		Title []string `schema:"title"`
	}
	type form struct {
		*Embedded
		IDs     []string            `schema:"ids"`
		ID      string              `schema:"IDS"`
		IPs     []net.IP            `schema:"ips"`
		IP      *net.IP             `schema:"ip"`
		At      time.Time           `schema:"at"`
		Items   *[]item             `schema:"items"`
		Next    *form               `schema:"next"`
		Attrs   map[string][]string `schema:"attrs"`
		Any     map[string]any      `schema:"any"`
		Skipped []string            `schema:"-"`
		Times   []time.Time         `schema:"times"`
		Ptrs    *[]*time.Time       `schema:"ptrs"`
		hidden  []string
		inside  item
		Plain   int
	}
	_, _ = form{}.hidden, form{}.inside
	d, exact := NewDecoder(), NewDecoder()
	exact.ExactNames(true)
	d.MaxSize(10)
	exact.MaxSize(10)
	texts := reflect.TypeFor[[]string]()
	text := reflect.TypeFor[string]()
	for _, tc := range []struct {
		key         string
		want, exact reflect.Type
	}{
		{"ids", texts, texts},
		{"IDS", text, text},
		{"PLAIN", reflect.TypeFor[int](), reflect.TypeFor[int]()},
		{"IPS", reflect.TypeFor[[]net.IP](), nil},
		{"times.0", reflect.TypeFor[time.Time](), reflect.TypeFor[time.Time]()},
		{"ips", reflect.TypeFor[[]net.IP](), reflect.TypeFor[[]net.IP]()},
		{"ip", reflect.TypeFor[*net.IP](), reflect.TypeFor[*net.IP]()},
		{"at", reflect.TypeFor[time.Time](), reflect.TypeFor[time.Time]()},
		{"title", texts, texts},
		{"embedded.title", texts, nil},
		{"items.0.name", text, text},
		{"items.3.tags", texts, texts},
		{"items.03.tags", texts, nil},
		{"ptrs.0", reflect.TypeFor[*time.Time](), reflect.TypeFor[*time.Time]()},
		{"items.11.tags", nil, nil},
		{"items.0", nil, nil},
		{"hidden", nil, nil},
		{"inside.tags", nil, nil},
		{"next", nil, nil},
		{"items.x.tags", nil, nil},
		{"items", nil, nil},
		{"next.next.ids", texts, texts},
		{"attrs.a.b", texts, texts},
		{"attrs", nil, nil},
		{"any.a", nil, nil},
		{"Skipped", nil, nil},
		{"plain", reflect.TypeFor[int](), reflect.TypeFor[int]()},
		{"nosuch", nil, nil},
		{"", nil, nil},
	} {
		if got := d.KeyType(reflect.TypeFor[*form](), tc.key); got != tc.want {
			t.Errorf("KeyType(%q) = %v, want %v", tc.key, got, tc.want)
		}
		if got := exact.KeyType(reflect.TypeFor[form](), tc.key); got != tc.exact {
			t.Errorf("with ExactNames, KeyType(%q) = %v, want %v", tc.key, got, tc.exact)
		}
	}
	for _, typ := range []reflect.Type{nil, texts, text, reflect.TypeFor[map[string][]string](), reflect.TypeFor[any]()} {
		if got := d.KeyType(typ, "ids"); got != nil {
			t.Errorf("KeyType of %v = %v, want nil", typ, got)
		}
	}
	if got := new(Decoder).KeyType(reflect.TypeFor[form](), "ids"); got != nil {
		t.Errorf("KeyType of a Decoder without a cache = %v, want nil", got)
	}
	if allocs := testing.AllocsPerRun(100, func() { d.KeyType(reflect.TypeFor[form](), "ids") }); allocs != 0 {
		t.Errorf("KeyType allocates %v times", allocs)
	}
}

// KeyType returns a type for just the keys by which Decode fills something from a text or a
// file, and that is the type of what it fills.
func TestDecoderKeyTypeAgreesWithDecode(t *testing.T) {
	t.Parallel()
	values := []string{"1", "true", "false", "ab", "1,2", "1m", "192.0.2.1", "2026-10-09T10:00:00Z", "file"}
	for _, test := range formTests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			typ := reflect.TypeOf(test.form)
			r := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // G404 - test data
			for config := range 32 {
				d := newForms(&metaStore{max: 100}, typ, config).d
				d.IgnoreUnknownKeys(false)
				decode := func(key, value string) (reflect.Value, error) {
					files := map[string][]*multipart.FileHeader{}
					if value == "file" {
						files[key], value = []*multipart.FileHeader{{Filename: "f"}}, ""
					}
					dst := reflect.New(typ)
					var errs MultiError
					errors.As(d.Decode(dst.Interface(), map[string][]string{key: {value}}, files), &errs)
					return dst.Elem(), errs[key]
				}
				keys, _ := formKeys{test.places, test.names}.random(r, 10)
				for _, key := range keys {
					var filled []reflect.Type
					without, _ := decode(key, "") //nolint:errcheck // makes the structs on the way all the same
					for _, value := range values {
						if with, err := decode(key, value); err == nil {
							filled = appendDiffering(filled, with, without)
						}
					}
					got := d.KeyType(typ, key)
					switch {
					case got != nil && filled == nil && throughHiddenPointer(d, typ, key): // only the caller can set that
					case (got != nil) != (filled != nil) || got != nil && !slices.Contains(filled, got):
						t.Errorf("config %d: KeyType(%q) = %v, but Decode fills %v", config, key, got, filled)
					}
				}
			}
		})
	}
}

// throughHiddenPointer reports whether key leads through an embedded pointer to an unexported
// struct, which Decode cannot allocate.
func throughHiddenPointer(d *Decoder, t reflect.Type, key string) bool {
	parts, err := d.cache.parsePathInfo(key, d.cache.getRoot(reflect.PointerTo(t)))
	if err != nil {
		return false
	}
	for _, part := range parts {
		for _, hop := range part.hops {
			for _, i := range hop.index {
				field := indirectType(t).Field(i)
				if t = field.Type; t.Kind() == reflect.Pointer && !field.IsExported() {
					return true
				}
			}
		}
		if t = indirectType(t); part.index >= 0 {
			t = t.Elem()
		}
	}
	return false
}

// appendDiffering appends the types of what differs in a and b, and of what that is in.
func appendDiffering(types []reflect.Type, a, b reflect.Value) []reflect.Type {
	n := len(types)
	switch a.Kind() {
	case reflect.Struct:
		for i := range a.NumField() {
			types = appendDiffering(types, a.Field(i), b.Field(i))
		}
	case reflect.Pointer:
		switch {
		case a.IsNil() != b.IsNil():
			types = append(types, a.Type())
		case !a.IsNil():
			types = appendDiffering(types, a.Elem(), b.Elem())
		}
	case reflect.Slice:
		if a.Len() != b.Len() {
			types = append(types, a.Type(), a.Type().Elem())
			break
		}
		for i := range a.Len() {
			types = appendDiffering(types, a.Index(i), b.Index(i))
		}
	case reflect.Map:
		if a.Len() != b.Len() {
			return append(types, a.Type().Elem())
		}
		for _, key := range a.MapKeys() {
			types = appendDiffering(types, a.MapIndex(key), b.MapIndex(key))
		}
	default:
		if !a.Equal(b) {
			types = append(types, a.Type())
		}
	}
	if len(types) > n && types[len(types)-1] != a.Type() {
		types = append(types, a.Type())
	}
	return types
}
