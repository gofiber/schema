package schema

import (
	"errors"
	"math/rand/v2"
	"mime/multipart"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/utils/v2"
)

// The forms that random keys are decoded into.
type (
	// LeafEmb has a field of each sort that a key can end at.
	LeafEmb struct {
		Name   string                  `schema:"name"`
		Qty    int16                   `schema:"qty"`
		Price  float64                 `schema:"price"`
		On     bool                    `schema:"on"`
		Note   *string                 `schema:"note"`
		Sizes  []uint8                 `schema:"sizes"`
		Tags   []string                `schema:"tags"`
		Refs   []*int32                `schema:"refs"`
		Attrs  map[string]string       `schema:"attrs"`
		Counts map[string]int          `schema:"counts"`
		Whole  *[]int8                 `schema:"whole"`
		Text   formText                `schema:"text"`
		Code   formCode                `schema:"code"`
		File   *multipart.FileHeader   `schema:"file"`
		Files  []*multipart.FileHeader `schema:"files"`
		hidden string                  //nolint:unused // names a field that no key sets
		secret map[string]string       //nolint:unused // so does this
		buried []formText              //nolint:unused // and this
	}
	// listForm has lists in each place. Its own are reached without a pointer, unlike those of
	// tailForm, whose embedded one each key follows.
	listForm struct {
		LeafEmb
		Item  listItem    `schema:"item"`
		Items []listItem  `schema:"items"`
		Links []*listItem `schema:"links"`
		Boxed *[]listItem `schema:"boxed"`
		Codes []formCode  `schema:"codes"`
		Tails []tailForm  `schema:"tails"`
	}
	tailForm struct {
		LeafEmb
		Items []listItem  `schema:"items"`
		Links []*tailForm `schema:"links"`
		*TailEmb
	}
	listItem struct {
		LeafEmb
		Same  string      `schema:"of_17_characters_"`
		Sub   LeafEmb     `schema:"sub"`
		Ptr   *LeafEmb    `schema:"ptr"`
		Lines []LeafEmb   `schema:"lines"`
		Texts []formText  `schema:"texts"`
		Codes []*formCode `schema:"codes"`
	}
	TailEmb struct {
		Extra string            `schema:"extra"`
		Marks map[string]string `schema:"marks"`
	}
	// twinsForm has names that differ only in case, and one of a struct that a field shadows.
	twinsForm struct {
		Lower    []string          `schema:"a"`
		Upper    []string          `schema:"A"`
		Attrs    map[string]string `schema:"b"`
		More     map[string]string `schema:"B"`
		Rows     []twinsForm       `schema:"rows"`
		Others   []TailEmb         `schema:"Rows"`
		*TwinEmb `schema:"info"`
		Info     struct {
			Lines []TailEmb `schema:"lines"`
			C     string    `schema:"c"`
		} `schema:"info"`
	}
	TwinEmb struct {
		Lines []TailEmb `schema:"lines"`
		Note  string    `schema:"note"`
	}
	// chainForm leads on through a pointer wherever a key can.
	chainForm struct {
		LeafEmb
		Grade *formGrade    `schema:"grade,default:2"`
		Code  *formCode     `schema:"code"`
		Next  *chainForm    `schema:"next"`
		Twin  *chainForm    `schema:"twin"`
		Items []chainForm   `schema:"items"`
		Boxed *[]*chainForm `schema:"boxed"`
		Flat  struct {
			Name string     `schema:"name"`
			Next *chainForm `schema:"next"`
		} `schema:"flat"`
		*ChainEmb
		*hiddenEmb
	}
	ChainEmb struct {
		*TailEmb
		Leaf  *defaultsLeaf  `schema:"leaf"`
		Lines []defaultsLeaf `schema:"lines"`
	}
	// hiddenEmb is embedded by a pointer that the decoder cannot set.
	hiddenEmb struct {
		Inner string            `schema:"inner"`
		Notes map[string]string `schema:"notes"`
	}
	// defaultsForm has fields that take a default.
	defaultsForm struct {
		defaultsLeaf `schema:"own"`
		Item         defaultsLeaf   `schema:"item"`
		Ptr          *defaultsForm  `schema:"ptr"`
		Far          *defaultsFar   `schema:"far"`
		Items        []defaultsLeaf `schema:"items"`
		Near         *defaultsNear  `schema:"near"`
		Odd          *defaultsOdd   `schema:"odd"`
		Last         []uint8        `schema:"last,default:1|2"`
	}
	// defaultsFar is what the pointers lead to. If a struct holds one by value, they can lead there.
	defaultsFar  defaultsLeaf
	defaultsNear struct {
		near *defaultsFar //nolint:unused // the decoder can only read it
		Far  *defaultsFar `schema:"far"`
		N    int          `schema:"n,default:1"`
	}
	// defaultsOdd has defaults that are errors.
	defaultsOdd struct {
		DefaultEmb `schema:"defaultemb,default:x"`
		Bad        int               `schema:"bad,default:x"`
		Codes      []formCode        `schema:"codes,default:3"`
		Attrs      map[string]string `schema:"attrs,default:x"`
		Leaf       defaultsLeaf      `schema:"leaf,default:x"`
		Form       *defaultsForm     `schema:"form"`
		Next       *defaultsOdd      `schema:"next"`
		Held       defaultsForm      `schema:"held"`
		near       *defaultsNear     //nolint:unused // as above
	}
	DefaultEmb struct {
		X int `schema:"x"`
	}
	defaultsLeaf struct {
		Name  string   `schema:"name,default:none"`
		Qty   int16    `schema:"qty,default:7"`
		Price float32  `schema:"price,default:0.5"`
		On    bool     `schema:"on,default:true"`
		Note  *string  `schema:"note,default:nil"`
		Sizes []uint8  `schema:"sizes,default:1|2"`
		Tags  []string `schema:"tags"`
		Grade *uint16  `schema:"grade,default:9"`
	}
	// checkedForm has required fields of each sort in each place.
	checkedForm struct {
		checkedLeaf
		Box   checkedRow     `schema:"box"`
		Far   *checkedRow    `schema:"far"`
		Rows  []checkedRow   `schema:"rows"`
		Links []*checkedLeaf `schema:"links,required"`
		Nodes []checkedNode  `schema:"nodes"`
		Tails []TailEmb      `schema:"tails,required"` // whose elements require nothing
	}
	checkedLine struct {
		checkedLeaf
		Box  checkedLeaf   `schema:"box,required"`
		Rows []checkedLeaf `schema:"rows,required"`
		Next *checkedLine  `schema:"next,required"`
	}
	// checkedTree has one field that stands for the lists of all trees in it, which require
	// nothing themselves.
	checkedTree struct {
		Rows  []checkedLeaf `schema:"rows"`
		Left  *checkedTree  `schema:"left"`
		Trees []checkedTree `schema:"trees"`
		Lines []checkedLine `schema:"lines"`
	}
	checkedRow struct {
		checkedLeaf
		Box   checkedLeaf   `schema:"box,required"`
		Far   *checkedLeaf  `schema:"far,required"`
		Rows  []checkedLeaf `schema:"rows,required"`
		Trees []checkedRow  `schema:"trees"`
		// A key provides this one in an element by any of its fields, and in the destination
		// only by its name.
		NeedEmb `schema:"needemb,required"`
	}
	checkedLeaf struct {
		ID    string                `schema:"id,required"`
		Qty   int                   `schema:"qty,required"`
		Tags  []string              `schema:"tags,required"`
		Attrs map[string]string     `schema:"attrs,required"`
		File  *multipart.FileHeader `schema:"file,required"`
		Note  *string               `schema:"note"`
	}
	NeedEmb struct {
		Marks map[string]string `schema:"marks"`
	}
	// boxedRows requires nothing itself, and neither do its rows.
	boxedRows struct {
		Rows []struct {
			Box struct {
				Rows []checkedLeaf `schema:"rows"`
			} `schema:"box"`
		} `schema:"rows"`
	}
	UnitEmb struct {
		Unit string `schema:"unit"`
	}
	// checkedNode requires elements of its own type, which no finite form has. It is not
	// checked for those.
	checkedNode struct {
		Nodes   []checkedNode `schema:"nodes,required"`
		ID      string        `schema:"id,required"`
		UnitEmb `schema:"unitemb,required"`
	}
	// kindsForm has nothing but fields of builtin kinds, which run no code of the caller's.
	kindsForm struct {
		Text  kinds[string]    `schema:"text"`
		Bool  kinds[bool]      `schema:"bool"`
		Int   kinds[int]       `schema:"int"`
		Int8  kinds[formLevel] `schema:"int8"`
		Int16 kinds[int16]     `schema:"int16"`
		Int64 kinds[int64]     `schema:"int64"`
		Uint8 kinds[uint8]     `schema:"uint8"`
		Uint  kinds[uint32]    `schema:"uint"`
		Float kinds[float32]   `schema:"float"`
		Real  kinds[float64]   `schema:"real"`
	}
	kinds[T any] struct {
		One     T     `schema:"one,default:1"`
		Ptr     *T    `schema:"ptr,default:1"`
		Many    []T   `schema:"many,default:1|1"`
		Ptrs    []*T  `schema:"ptrs"`
		Set     *[]T  `schema:"set"`
		SetPtrs *[]*T `schema:"setptrs"`
	}
	// customForm has nothing but fields that convert themselves.
	customForm struct {
		customLeaf
		Sub customLeaf `schema:"sub"`
	}
	customLeaf struct {
		Bytes  custom[formBytes]  `schema:"bytes"`
		Text   custom[formText]   `schema:"text"`
		Long   custom[longText]   `schema:"long"`
		Boxed  custom[boxedText]  `schema:"boxed"`
		Grade  custom[formGrade]  `schema:"grade"`
		Code   custom[formCode]   `schema:"code"`
		Amount custom[formAmount] `schema:"amount"`
		Pair   custom[formPair]   `schema:"pair"`
		Time   custom[time.Time]  `schema:"time"`
	}
	custom[T any] struct {
		One  T    `schema:"one"`
		Ptr  *T   `schema:"ptr"`
		Many []T  `schema:"many"`
		Ptrs []*T `schema:"ptrs"`
		Set  *[]T `schema:"set"`
	}
	// formText is a struct that does as formBytes.
	formText  struct{ formBytes }
	formLevel int8
	// longText is a formText of more bytes than isZeroAt compares, and boxedText has its
	// UnmarshalText from a pointer that it embeds.
	longText struct {
		formText
		Pad [len(zeroes)]byte
	}
	boxedText struct{ *BoxText }
	BoxText   struct{ formText }
	// These have converters. That of formCode takes precedence over its UnmarshalText.
	formCode   struct{ formText }
	formAmount int64
	formPair   []string
	// lettersForm has names that start with other things than letters.
	lettersForm struct {
		Digit []TailEmb         `schema:"0"`
		Under map[string]string `schema:"_x"`
		Wide  []TailEmb         `schema:"Émil"`
		Brack *[]TailEmb        `schema:"[z]"`
		Plain string            `schema:"~p"`
	}
)

// formBytes writes to the text that it is given, keeps it, and appends what it held before.
type formBytes []byte

func (f *formBytes) UnmarshalText(text []byte) error {
	if string(text) == "boom" {
		panic("boom")
	}
	for i := range text {
		text[i] ^= 0x20
	}
	if *f = append(append(text, '!'), *f...); len(text) > 4 {
		return errors.New("too long")
	}
	return nil
}

// formGrade is a number that unmarshals itself.
type formGrade uint8

func (g *formGrade) UnmarshalText(text []byte) error {
	*g += formGrade(len(text))
	if len(text) > 3 {
		return errors.New("too long")
	}
	return nil
}

// formKeys is what the keys of random forms are put together from: where fields lie, with .
// for the form itself and # for the index of an element, and the names of fields, with * for
// a number of entries of a map.
type formKeys struct{ places, names string }

var formValues = []string{"", "", "0", "1", "1", "7", "x", "300", "-3", "1.5", "-0", "on", "true", "1,2", "1,,2", "a,b", ",", "much too long", "2,x", "2001-02-03T04:05:06Z"}

// random returns at least n pairs that name a few of the fields in a few of the places. They
// mostly come as forms send them, the fields of an element one after the other and the elements
// in order, or as tables do, field by field. Some are swapped, repeated or spelled otherwise, and
// in a few forms all are.
func (f formKeys) random(r *rand.Rand, n int) (keys, values []string) {
	pick := func(from []string) string { return from[r.IntN(len(from))] }
	some := func(from string, n int) []string {
		picked, all := make([]string, n), strings.Fields(from)
		for i := range picked {
			if picked[i] = pick(all); r.IntN(12) == 0 {
				picked[i] = strings.ToUpper(picked[i])
			}
		}
		return picked
	}
	places, names, texts := some(f.places, 4), some(f.names, 8), formValues
	send := func(key string, again int) {
		keys, values = append(keys, key), append(values, pick(texts))
		for r.IntN(6) < again {
			keys, values = append(keys, key), append(values, pick(texts))
		}
		if r.IntN(15) < again { // one more value for a key just before
			keys, values = append(keys, keys[len(keys)-1-r.IntN(min(len(keys), 3))]), append(values, pick(texts))
		}
	}
	for len(keys) < n {
		place, rows := strings.TrimPrefix(pick(places), "."), 1
		if strings.Contains(place, "#") {
			rows = 1 + r.IntN(1+min(n, 80)/2)
		}
		fields := make([]string, 1+r.IntN(5))
		for i := range fields {
			fields[i] = pick(names)
		}
		// Most of the values are any, or ones that most fields take, or half of them empty.
		texts = [][]string{formValues, formValues, formValues[2:6], formValues[2:6], formValues[:4]}[r.IntN(5)]
		byField, again := r.IntN(5) == 0, r.IntN(2)
		for i := range rows * len(fields) {
			row, field := i/len(fields), i%len(fields)
			if byField {
				row, field = i%rows, i/rows
			}
			key := strings.ReplaceAll(place, "#", strconv.Itoa(row)) + fields[field]
			if entries, ok := strings.CutSuffix(key, "*"); ok {
				for i := range 1 + r.IntN(8) {
					send(entries+strconv.Itoa(i+again*r.IntN(30)), again)
				}
				continue
			}
			send(key, again)
		}
	}
	if r.IntN(12) == 0 {
		r.Shuffle(len(keys), func(i, j int) { keys[i], keys[j] = keys[j], keys[i] })
	}
	for range min(len(keys), r.IntN(4)) {
		i, j := r.IntN(len(keys)), r.IntN(len(keys))
		switch r.IntN(4) {
		case 0:
			keys[i], keys[j] = keys[j], keys[i]
		case 1:
			keys[i] = keys[j]
		case 2:
			keys[i] = strings.ToUpper(keys[i])
		case 3:
			odd := []string{".01.", ".001.", ".+1.", ".-1.", ".1x.", ".1/.", "..", ".", ".1001.", ".1.1.", ".40."}
			keys[i] = strings.Replace(keys[i], ".1.", pick(odd), 1)
		}
	}
	return keys, values
}

// otherWays has the parts of keys that make no difference to what they name.
var otherWays = strings.NewReplacer("leafemb.", "", "tailemb.", "", "chainemb.", "", "hiddenemb.", "", "needemb.", "", "unitemb.", "", "defaultemb.", "", "own.", "", "checkedleaf.", "", "customleaf.", "", "info.", "")

// oddIndex is an index with a sign or with zeros in front.
var oddIndex = regexp.MustCompile(`\.[+-]?0*(\d)`)

// orderCounts reports whether the order of keys can make a difference, because two of them name
// the same field or one names a field that another goes on below. A map gives them in any order.
func orderCounts(keys []string) bool {
	named := map[string]string{}
	for _, key := range keys {
		field := strings.ToLower(key)
		if strings.HasSuffix(field, "emb") && len(keys) > 1 {
			return true // it names a struct whose fields other keys can name without it
		}
		field = oddIndex.ReplaceAllString(otherWays.Replace(field), ".$1")
		if other, ok := named[field]; ok && other != key {
			return true
		}
		named[field] = key
	}
	for field := range named {
		for i := range len(field) {
			if _, ok := named[field[:i]]; ok && field[i] == '.' {
				return true
			}
		}
	}
	return false
}

// decodeByPaths is DecodeValues the long way, for a call that can allocate left bytes: it
// decodes each key by the path that parsePathInfo returns for it, and looks at the paths and at
// the destination for the defaults and the required fields.
func decodeByPaths(d *Decoder, dst any, left int, keys, values []string, files map[string][]*multipart.FileHeader) (err error) {
	defer recoverError(&err)
	keys, values = withFileKeys(files, keys, values, nil, nil)
	src, v := pairsMap(keys, values), reflect.ValueOf(dst).Elem()
	info := d.cache.get(v.Type())
	type checks struct {
		groups []requiredGroup
		there  []uint64
	}
	state := map[string]*checks{"": {info.requiredGroups, make([]uint64, len(info.requiredGroups))}} // by the element
	var errs MultiError
	var provided providedFields
	grow := growTracker{provided: &provided, used: maxAllocBytes - left}
	for i, key := range keys {
		if slices.Index(keys, key) < i {
			continue
		}
		if fhs, ok := files[key]; ok {
			src[key] = valuesOfFileKey(fhs)
		}
		parts, err := d.cache.parsePathInfo(key, info)
		if err == nil && info.exact && d.cache.spelledOther(key, parts, info.structMeta) {
			err = errInvalidPath
		}
		var id []byte // of the element that a part starts in
		for n := 0; err == nil && n < len(parts); n++ {
			at, part := state[string(id)], &parts[n]
			for g := range at.groups {
				if leads, named, whole := hopsLeadTo(part.hops, at.groups[g].index); leads && (named || n > 0) {
					at.groups[g].settledBy(whole && n == len(parts)-1).settle(&at.there[g], 1, src[key], d.zeroEmpty)
				}
			}
			if n == len(parts)-1 || part.index > d.maxSize || part.field.elemStruct == nil {
				break
			}
			if id = appendElementID(id, part.hops, part.index); state[string(id)] == nil {
				groups := d.cache.get(part.field.elemStruct).elementPlan().checks
				state[string(id)] = &checks{groups, make([]uint64, len(groups))}
			}
		}
		if err == nil {
			err = d.decode(v, key, parts, src[key], files[key], &grow, false)
		} else if errors.Is(err, errInvalidPath) {
			if err = nil; !d.ignoreUnknownKeys {
				err = UnknownKeyError{Key: key}
			}
		}
		errs = appendError(errs, key, err)
	}
	provided.settle()
	w := defaultsWalk{root: info, n: 1, grow: growTracker{used: grow.used}}
	w.walked[0] = structAt(v.Addr().UnsafePointer(), v.Type())
	errs = mergeErrors(errs, d.setDefaults(info, v, &w, &provided))
	for id, at := range state {
		elem, name := v, ""
		if id != "" {
			if elem, name = elementMadeValue(v, id), elementName(d.cache, info, id)+"."; !elem.IsValid() {
				continue
			}
		}
		for i, g := range at.groups {
			if key := name + g.key; at.there[i] == 0 || !fieldReachable(elem, g.index, g.field.whole) {
				errs = appendError(errs, key, EmptyFieldError{Key: key})
			}
		}
	}
	if errs == nil {
		return nil
	}
	return errs
}

// decodeWithin is DecodeValues for a call that can allocate only left bytes.
func decodeWithin(d *Decoder, dst any, left int, keys, values []string, files map[string][]*multipart.FileHeader) error {
	keys, values = withFileKeys(files, keys, values, nil, nil)
	info, meta, base, err := d.destination(dst)
	if err != nil {
		return err
	}
	p := pairs{keys: keys, values: values, slots: make([]int32, len(keys)), files: len(files)}
	p.used = maxAllocBytes - left
	return d.decodeResolved(dst, info, meta, base, &p, files)
}

// forms decodes the same into three forms: want by decodeByPaths, pairs by DecodeValues, and
// mapped by Decode.
type forms struct {
	d, ref              *Decoder
	want, pairs, mapped reflect.Value // pointers to a form
	current             reflect.Value // the one that is decoded into, for the code of a converter
	ordered             bool          // whether the order of keys can have made a difference, so that mapped is left out
}

// newForms returns forms of the type typ. The bits of config set the options of the decoders. The
// one for decodeByPaths has metadata of its own from store.
func newForms(store *metaStore, typ reflect.Type, config int) *forms {
	f := &forms{want: reflect.New(typ), pairs: reflect.New(typ), mapped: reflect.New(typ), d: NewDecoder(), ref: sharingDecoder(store)}
	for _, d := range []*Decoder{f.d, f.ref} {
		d.RegisterConverter(formCode{}, func(value string) reflect.Value {
			switch {
			case value == "boom":
				panic(errors.ErrUnsupported)
			case value == "move":
				move(f.current.Elem())
			case len(value) > 4:
				return reflect.Value{}
			}
			return reflect.ValueOf(formCode{formText{formBytes("code " + value)}})
		})
		d.RegisterConverterE(formAmount(0), func(value string) (reflect.Value, error) {
			n, err := strconv.Atoi(value)
			return reflect.ValueOf(10 * n), err
		})
		d.RegisterConverter(formPair(nil), func(value string) reflect.Value { return reflect.ValueOf(strings.SplitN(value, ",", 2)) })
		d.IgnoreUnknownKeys(config&1 != 0)
		d.ZeroEmpty(config&2 != 0)
		d.ExactNames(config&4 != 0)
		if size := config >> 3; size > 0 {
			d.MaxSize(size - 1)
		}
	}
	return f
}

// set makes the forms what form returns a pointer to.
func (f *forms) set(form func() any) {
	f.want, f.pairs, f.mapped = reflect.ValueOf(form()), reflect.ValueOf(form()), reflect.ValueOf(form())
}

// fill sets the forms at random, all to the same. If again is set, some of their pointers lead
// to the same struct, or back to one that they are in.
func (f *forms) fill(seed uint64, again bool) {
	for _, dst := range []reflect.Value{f.want, f.pairs, f.mapped} {
		var structs map[reflect.Type][]reflect.Value
		if again {
			structs = map[reflect.Type][]reflect.Value{}
		}
		fillRandom(rand.New(rand.NewPCG(seed, 0)), dst.Elem(), 3, structs) //nolint:gosec // G404 - the same each time
	}
}

// move gives v the same lists, and structs behind pointers, at other addresses.
func move(v reflect.Value) {
	switch {
	case !v.CanSet() || v.IsZero():
	case v.Kind() == reflect.Struct:
		for i := range v.NumField() {
			move(v.Field(i))
		}
	case v.Kind() == reflect.Slice:
		v.Set(reflect.AppendSlice(reflect.MakeSlice(v.Type(), 0, v.Len()), v))
		for i := range v.Len() {
			move(v.Index(i))
		}
	case v.Kind() == reflect.Pointer:
		fresh := reflect.New(v.Type().Elem())
		fresh.Elem().Set(v.Elem())
		v.Set(fresh)
		move(fresh.Elem())
	}
}

// decode decodes pairs each way, in a call that can allocate left bytes, and checks that the
// forms stay alike and the errors are the same.
func (f *forms) decode(t *testing.T, left int, keys, values []string, files map[string][]*multipart.FileHeader) {
	t.Helper()

	f.current = f.want
	wantErr := decodeByPaths(f.ref, f.want.Interface(), left, keys, values, files)
	// The keys lie in a buffer that is written to again.
	buffer, sent, at := []byte(strings.Join(keys, "")), make([]string, len(keys)), 0
	for i, key := range keys {
		sent[i], at = utils.UnsafeString(buffer[at:at+len(key)]), at+len(key)
	}
	f.current = f.pairs
	var err error
	if left < maxAllocBytes {
		err = decodeWithin(f.d, f.pairs.Interface(), left, sent, values, files)
	} else {
		err = f.d.DecodeValues(f.pairs.Interface(), sent, values, files)
	}
	how, got, same := "DecodeValues", f.pairs, reflect.DeepEqual(err, wantErr)
	clear(buffer)                      // which the errors share
	_, several := wantErr.(MultiError) //nolint:errorlint // it is not wrapped
	f.ordered = f.ordered || left < maxAllocBytes || wantErr != nil && !several || slices.Contains(values, "move") || orderCounts(keys)
	if !f.ordered && same && reflect.DeepEqual(got.Interface(), f.want.Interface()) {
		how, got, f.current = "Decode", f.mapped, f.mapped
		err = f.d.Decode(got.Interface(), pairsMap(keys, values), files)
		same = reflect.DeepEqual(err, wantErr)
	}
	if !same || !reflect.DeepEqual(got.Interface(), f.want.Interface()) {
		t.Fatalf("%s of %q=%q, %d files, %d bytes left: decoded\n%+v with errors\n%#v, want\n%+v with\n%#v", how, keys, values, len(files), left, got, err, f.want, wantErr)
	}
}

// leafNames are the names in a LeafEmb, and some that are none.
const leafNames = " name qty price on note sizes tags refs attrs.* attrs.a.b attrs.name attrs attrs. attrs.. counts.* whole text code file files hidden secret.k buried.0 nosuch nosuch.0.x leafemb.name"

// formTests has the forms, with what random keys for them are made of. rounds is how many random
// ones a test takes, and little is set for forms in which no list grows.
var formTests = []struct {
	name          string
	form          any
	rounds        int
	little        bool
	places, names string
}{
	{
		"lists", listForm{}, 300, false,
		". leafemb. item. item.sub. item.ptr. item.lines.#. items.#. items.#. items.#. items.#.sub. items.#.ptr. items.1.lines.#. items.#.lines.0. links.#. links.#.sub. links.0.lines.#. boxed.#. boxed.1.lines.#. tails.#. tails.#.items.0. tails.1.links.#.",
		leafNames + leafNames + " extra marks.* tailemb.extra texts.0 texts.1 texts.2 texts.0. texts.0.x codes.0 codes.1 codes.3 codes. sub ptr lines lines.0 lines.x.name lines.13.name",
	},
	{
		"twins", twinsForm{}, 200, false,
		". . rows.#. Rows.#. info. info.lines.#. INFO.lines.#. rows.0.info.",
		"a A b.* B.* B. c info.note extra marks.* info info.nosuch x xx nosuch",
	},
	{
		"pointers", chainForm{}, 200, false,
		". . next. next. next.next. next.twin.next. twin. twin.next. items.#. items.#.next. items.#.next.next. items.#.twin. next.items.#. next.items.#.next. boxed.#. boxed.#.next. flat. flat.next. chainemb. next.chainemb. items.#.next.chainemb.tailemb.",
		leafNames + " grade code code extra marks.* leaf.name leaf.tags lines.0.qty lines.1.name inner notes.* hiddenemb.inner next twin flat chainemb next.nosuch",
	},
	{
		"pointers, little room", chainForm{}, 200, true,
		". next. next.next. twin. flat. flat.next.", leafNames + " grade code extra marks.* leaf.name leaf.sizes inner",
	},
	{
		"defaults", defaultsForm{}, 200, false,
		". own. item. ptr. ptr.ptr. ptr.item. far. items.#. ptr.items.#. odd. near. near.far.", "name name qty price on note sizes tags grade own item ptr last bad n nosuch",
	},
	{
		"defaults, little room", defaultsForm{}, 400, true,
		". . item. ptr. ptr.item. far. odd. near. near.far.", "name name qty price on note sizes tags grade own item last n",
	},
	{
		"defaults that are errors", defaultsOdd{}, 200, true,
		". form. next. leaf. held. near.", "bad codes attrs.* attrs leaf leaf.name name qty form x defaultemb defaultemb.x",
	},
	{
		"required", checkedForm{}, 300, false,
		". . checkedleaf. box. box.box. box.rows.#. far. far.far. rows.#. rows.#. rows.#. rows.#.box. rows.#.far. rows.#.rows.#. rows.1.trees.#. rows.0.trees.#.rows.0. links.#. links.#. nodes.#. nodes.0.nodes.#.",
		"id id qty qty tags tags attrs.* file file note marks.* marks.* needemb needemb.marks.0 unit unitemb unitemb.unit box far rows.0 nosuch",
	},
	{
		"required, in trees", checkedTree{}, 300, false,
		"rows.#. left.rows.#. trees.#.rows.#. trees.#.rows.0. left.trees.0.rows.#. trees.0.left.rows.#. lines.#. lines.#.box. lines.#.next. lines.#.rows.#. lines.#.rows.#.", "id qty tags attrs.0 file",
	},
	{
		"every kind", kindsForm{}, 200, true,
		"text. bool. int. int8. int16. int64. uint8. uint. float. real.", "one one ptr ptr many ptrs set setptrs nosuch",
	},
	{
		"converters", customForm{}, 400, true,
		"bytes. text. long. boxed. grade. code. code. amount. pair. time. customleaf.text. sub.bytes. sub.long. sub.code. sub.grade. sub.time.",
		"one one ptr ptr many many ptrs ptrs set many.0 many.2 many.1.x ptrs.1 set.1 one.text nosuch",
	},
}

// However the pairs of a form lie, whichever shortcuts decode them, and whatever is in the
// destination, the result and the errors are those of one key after the other. So they are if
// the call may allocate little, for forms in which no list grows.
func TestFormsDecodeAsKeyByKey(t *testing.T) {
	t.Parallel()

	for _, test := range formTests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			r := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // G404 - test data
			store := &metaStore{max: 100}
			for range test.rounds {
				f := newForms(store, reflect.TypeOf(test.form), r.IntN(32))
				again := r.IntN(3) == 0
				if seed := r.Uint64(); r.IntN(2) == 0 { // some are not empty, and in some of those several pointers lead to a struct
					f.ordered = again
					f.fill(seed, again)
				}
				for range 1 + r.IntN(2) {
					n := []int{0, 1, 1, 2, 3, 3, 5, 10, 10, 20, 30, 70}[r.IntN(12)]
					if r.IntN(40) == 0 {
						n = maxPooledPairs + 1
					}
					keys, values := formKeys{test.places, test.names}.random(r, n)
					files, left := map[string][]*multipart.FileHeader{}, maxAllocBytes
					if test.little && r.IntN(2) == 0 {
						keys = slices.Compact(slices.Sorted(slices.Values(keys)))
						if keys = keys[:min(len(keys), maxScanPairs)]; !orderCounts(keys) { // so that no pairs are grouped
							left = r.IntN(300)
						}
						values = values[:len(keys)]
					}
					switch k := r.IntN(8); {
					case len(keys) == 0:
					case k < 2:
						for range 1 + r.IntN(len(keys)) {
							files[keys[r.IntN(len(keys))]] = []*multipart.FileHeader{{Filename: "1"}, {Filename: "2"}}[:r.IntN(3)]
						}
					case k == 2:
						values[r.IntN(len(values))] = "boom"
					case k < 5 && !again:
						for range 1 + len(values)/10 {
							values[r.IntN(len(values))] = "move"
						}
					}
					// Pairs that are grouped have the whole budget, whatever is left.
					sent, _ := withFileKeys(files, keys, values, nil, nil)
					if _, apart := f.d.cache.resolve(f.d.cache.get(f.want.Type().Elem()).structMeta, sent, make([]int32, len(sent))); apart {
						left = maxAllocBytes
					}
					f.decode(t, left, keys, values, files)
				}
			}
		})
	}
}

// FuzzDecode decodes whatever pairs a client could send as key by key. form is the place of the form
// in formTests, config sets the decoders' options, and bit i of files is set if key i names a file.
// The forms are empty at first if seed is 0. What decoders keep makes the coverage vary, and with
// that go test takes long to shorten each input, unless it is run with -fuzzminimizetime 10x.
func FuzzDecode(f *testing.F) {
	r := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // G404 - test data
	for i, test := range formTests {
		keys, values := formKeys{test.places, test.names}.random(r, 8)
		for i, value := range values {
			keys[i] += "=" + value
		}
		f.Add(strings.Join(keys, "&"), uint8(i), uint8(i), uint8(i&1), uint64(i%4)) //nolint:gosec // G115 - there are few forms
	}
	store := &metaStore{max: 100}
	f.Fuzz(func(t *testing.T, query string, form, config, files uint8, seed uint64) {
		if len(query) > 512 {
			return // the lists could come close to the budget, where the ways to decode differ
		}
		keys, values := splitPairs(query)
		fhs := map[string][]*multipart.FileHeader{}
		for i := range min(len(keys), 8) {
			if files>>i&1 != 0 {
				fhs[keys[i]] = []*multipart.FileHeader{{Filename: "1"}}
			}
		}
		fs := newForms(store, reflect.TypeOf(formTests[int(form)%len(formTests)].form), 8+int(config)) // MaxSize is 31 at most
		if seed != 0 {
			fs.ordered = seed%3 == 0 && !slices.Contains(values, "move")
			fs.fill(seed, fs.ordered)
		}
		for range 2 {
			fs.decode(t, maxAllocBytes, keys, values, fhs)
		}
	})
}

// Forms that random ones are seldom like.
func TestOddFormsDecodeAsKeyByKey(t *testing.T) {
	t.Parallel()

	store := &metaStore{max: 100}
	decode := func(form any, config int, query string) {
		t.Helper()
		keys, values := splitPairs(query)
		f := newForms(store, reflect.TypeOf(form), config)
		for range 2 { // the second time the decoder knows the paths
			f.decode(t, maxAllocBytes, keys, values, nil)
		}
	}
	for _, tt := range []struct {
		form  any
		query string
	}{
		// A key that names a field again takes back what the one before provided, or left zero.
		{checkedForm{}, "id=x&checkedleaf.id&tags=x&checkedleaf.tags&attrs.a=1"},
		{defaultsOdd{}, "leaf.name=x&leaf&form.qty=1&LEAF.name&bad=1"},
		{defaultsOdd{}, "leaf.name=x&leaf&LEAF.name&form.qty=1&bad=1"},
		// Keys for the rows of a required list provide it.
		{checkedForm{}, "tails.0.extra=x&tails.1.extra=y"},
		// A name of which only a letter in the middle differs, and an index that is too large.
		{listForm{}, "items.0.of_17_characters_=1&items.0.of_17_chXracters_=2&item.of_17_chXracters_=3&item.name=4"},
		{twinsForm{}, "info.lines.1001.extra=1&INFO.lines.1001.extra=2&rows.0.info.lines.1001.extra=3&rows.0.INFO.lines.1001.nosuch=4&INFO.note=5"},
		// Keys without a name or with one of nothing else, between those that repeat.
		{twinsForm{}, "&a=1&&A=3&a=4&.=5&info.c=6&.=7&info.c=8&info=9&A=10&a_name_of_more_than_sixteen_letters=x&A=11"},
		{lettersForm{}, "0.1.extra=1&_x.a=2&_X.b=3&Émil.0.extra=4&émil.1.extra=5&[z].2.extra=6&{z].0.extra=7&~p=8&^p=9&1.0.extra=1&É=2"},
		// Only a struct in the rows of one list leads to the rows that require something.
		{boxedRows{}, "rows.0.box.rows.1.id=1&rows.1.box.rows.0.qty=1"},
		// The code of the caller panics between two fields that are set at their offsets.
		{customForm{}, "text.one=a&bytes.one=boom&grade.one=1"},
	} {
		for config := range 8 {
			decode(tt.form, config, tt.query)
		}
	}

	// The destination lies in a struct that one of its pointers leads to. What keys set to zero
	// there stays so.
	f := newForms(store, reflect.TypeFor[defaultsForm](), 0)
	f.set(func() any {
		odd := new(defaultsOdd)
		odd.Held.Odd = odd
		return &odd.Held
	})
	keys, values := splitPairs("own.qty=0&item.on=false")
	f.decode(t, maxAllocBytes, keys, values, nil)
	// The key of a file that names no file has no value. With ZeroEmpty, that does not take back
	// the list that it goes through, in whichever order a map gives the keys.
	f = newForms(store, reflect.TypeFor[checkedForm](), 2)
	for range 50 {
		f.decode(t, maxAllocBytes, []string{"tails.0.extra"}, []string{"x"}, map[string][]*multipart.FileHeader{"tails.1.extra": nil})
	}

	// Structs with as many fields that are required, or have a default, as sets of bits hold, or more.
	for _, n := range []int{63, 64, 65, 130, 300} {
		for _, option := range []string{",required", ",default:7"} {
			fields, pairs := make([]reflect.StructField, n), make([]string, n)
			for i := range fields {
				name := strconv.Itoa(i)
				fields[i], pairs[i] = reflect.StructField{Name: "F" + name, Type: reflect.TypeFor[int](), Tag: reflect.StructTag(`schema:"f` + name + option + `"`)}, "f"+name+"=0"
			}
			typ := reflect.StructOf(fields)
			lists := reflect.StructOf([]reflect.StructField{{Name: "L", Type: reflect.SliceOf(typ), Tag: `schema:"l"`}})
			for _, without := range []int{0, n / 2, n - 1} {
				some := slices.Delete(slices.Clone(pairs), without, without+1)
				decode(reflect.Zero(typ).Interface(), 2, strings.Join(some, "&"))
				decode(reflect.Zero(typ).Interface(), 2, pairs[without])
				decode(reflect.Zero(lists).Interface(), 0, "l.0."+strings.Join(some, "&l.0.")+"&l.1."+strings.Join(pairs, "&l.1."))
			}
		}
	}
}
