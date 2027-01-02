package schema

import (
	"net"
	"reflect"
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
		Plain   int
	}
	d, exact := NewDecoder(), NewDecoder()
	exact.ExactNames(true)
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
