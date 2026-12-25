package schema

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"
)

// encPlan is how to encode a struct type. It is tagged with the configuration
// generation it was built under. Lookups ignore plans from older generations. Any
// Encode that starts after a reconfiguration returns therefore sees the new
// configuration, even if a racing build stored a stale plan after the clear.
type encPlan struct {
	typ reflect.Type
	// addr is typeAddr(typ), which a lookup compares in one word, as for
	// cacheEntry.
	addr uintptr
	gen  uint64
	// fields has the struct's fields in order. In place of one that is a struct, it has
	// those of the struct if that is flat, see takeIn.
	fields []encField
	// scratch is how many values can go in the array that encode makes for short ones.
	scratch int
	// freshKeys reports that encoding a value of this type into an empty map
	// writes every key at most once. For that, no two fields may share a name,
	// nor one with a field of the structs that they hold or point to, whose keys
	// land in the same map without a prefix. encode can then assign each key
	// outright, without reading it back to append.
	freshKeys bool
	// keys has those keys for newTo, if it can pay off, and always is how many of the
	// struct's own are written whatever it holds.
	keys   []string
	always int
	// ptr is for valueAt.
	ptr any
	// unboxed is set if an interface holds such a struct itself (see heldAsItself).
	unboxed bool
	// reflects is set if a field is of shapeOther.
	reflects bool
}

// value returns the struct at base. It is v if that is valid.
func (p *encPlan) value(v reflect.Value, base unsafe.Pointer) reflect.Value {
	switch {
	case v.IsValid():
		return v
	case p.ptr == nil:
		return reflect.NewAt(p.typ, base).Elem()
	}
	return valueAt(p.ptr, base)
}

// newTo reports whether dst has none of the keys that encoding the struct writes. It
// looks only if dst has few keys, and fewer than it would if the struct had been encoded
// into it before.
func (p *encPlan) newTo(dst map[string][]string) bool {
	if len(dst) >= p.always || len(dst) > maxOtherKeys || len(p.keys) == 0 {
		return false
	}
	for key := range dst {
		if slices.Contains(p.keys, key) {
			return false
		}
	}
	return true
}

// maxOtherKeys is how many keys a map can have for newTo to look at them.
const maxOtherKeys = 8

// encField is the precomputed encoding plan for one struct field.
type encField struct {
	name   string
	typ    reflect.Type
	other  *encOther // set for shapeOther
	offset uintptr   // in the struct that the plan is for
	idx    int       // in its own struct
	// shape tells how to encode the field. It goes by the offset if the field is a
	// scalar that this package formats, a pointer to one, a slice of either or a pointer
	// to a struct, and the caller has no encoder for that. kind is the reflect.Kind of
	// the scalar or struct. For shapeOther, it is that of the field if empty can tell by
	// the offset, and Invalid otherwise.
	kind, shape uint8
	omitEmpty   bool
	// hidden is set if the field is unexported, and hides if all that it holds is hidden
	// with it. The exported fields of an embedded struct are not.
	hidden, hides bool
	// alone is set for a number whose text no other can share an allocation with.
	alone bool
}

// The shapes that a field can have besides those of a default.
const (
	shapePointers = shapeSlice + 1 + iota // a slice of pointers to scalars
	shapeStruct                           // a pointer to a struct
	shapeOther                            // anything else
)

// of returns the field of the struct v, which the plan is for.
func (f *encField) of(v reflect.Value) reflect.Value {
	if f.other != nil && f.other.in != nil {
		v = f.other.in.of(v)
	}
	return v.Field(f.idx)
}

// short reports whether what encode writes for a value or a nil pointer of the field's
// can go in the array for short ones. Such output is allocated by this package's numeric,
// bool and float formatters, or static.
func (f *encField) short() bool {
	switch f.shape {
	case shapeOther:
		return f.other.scratchSafe || f.other.nilAsNull
	case shapeSlice, shapePointers:
		return false
	}
	return reflect.Kind(f.kind) != reflect.String
}

// isStruct reports whether the field is a struct whose fields are encoded.
func (f *encField) isStruct() bool {
	return f.shape == shapeOther && f.other.isStruct
}

// leadsOn reports whether the field is a pointer to a struct whose fields are encoded.
// hidden tells whether it is unexported, or what it lies in is.
func (f *encField) leadsOn(hidden bool) bool {
	if f.shape != shapeOther {
		return f.shape == shapeStruct
	}
	// An encoder of the struct takes it, unless it is hidden.
	return f.other.recurseStructPtr && (f.other.enc == nil || hidden)
}

// empty reports whether the field of shapeOther at p is a nil pointer or a zero scalar,
// which omitempty leaves out.
func (f *encField) empty(p unsafe.Pointer) bool {
	switch k := reflect.Kind(f.kind); k {
	case reflect.Invalid:
		return false
	case reflect.Pointer:
		return *(*unsafe.Pointer)(p) == nil
	default:
		return zeroScalar(p, k)
	}
}

// encOther is how to encode a field of shapeOther, through reflection.
type encOther struct {
	enc     encoderFunc // immediate encoder; nil for structs and slices
	elemEnc encoderFunc // slice element encoder, when the field is a slice
	// ptr is for valueAt, and val and itself for heldAt, if there is one of the two.
	ptr, val any
	itself   bool
	// plain is set if enc takes each value of the field, which is not unexported, and its
	// output gets a slice of its own. list is set for lists, if they are not unexported.
	plain, list bool
	// in is the struct that the field lies in, if that is itself a field which the plan has
	// taken in.
	in *encField
	// recurseStructPtr marks pointer-to-struct fields whose pointer type has no
	// custom encoder. Non-nil values are encoded by recursing into the element,
	// unless enc, the encoder of the struct type, can take the value.
	recurseStructPtr bool
	// scratchSafe marks fields whose encoder output is allocated by this
	// package's numeric, bool and float formatters. Such output can never alias
	// a large buffer of the caller's, so it may be batched in encode's shared
	// scratch.
	scratchSafe bool
	// zero is set for a struct that enc encodes if its type decides omitempty for
	// itself, through an IsZero method. It holds a nil pointer to the type, in place
	// of which isZeroAt puts one to the value.
	zero     zeroer
	isStruct bool
	// nilAsNull marks pointer fields whose element has no immediate encoder:
	// structs recursed into via recurseStructPtr, and unsupported types. Their
	// nil values encode as "null", as they do for pointer fields whose element
	// can be encoded.
	nilAsNull bool
	// behind is the encoder of what the elements of the list point to and elemPtr a nil
	// pointer to such, if nothing but that makes elemEnc.
	behind  encoderFunc
	elemPtr any
	// elemPtrNil marks slice fields whose element is a pointer type with no
	// encoder (e.g. []*Struct). Nil elements encode as "null", as they did
	// historically, and a non-nil one is an error.
	elemPtrNil bool
	// err is the error for a value that no encoder takes, if it can hold others. That
	// names the type. To format such a value would walk everything it holds, and for a map
	// or slice that holds itself that never ends until the stack runs out.
	err error
}

// encConfig is all that the plans of an encoder depend on. What it holds is never
// changed, but replaced.
type encConfig struct {
	tag    string
	custom map[reflect.Type]encoderFunc // the registered encoders
	gen    uint64                       // the generation: how many there have been before
}

// plan returns the plan of the struct type t, without a generation. It can be shared.
func (c encConfig) plan(t reflect.Type) *encPlan {
	if len(c.custom) > 0 {
		return c.build(t)
	}
	known := sharedEncTypes.get(c.tag, t)
	p := known.plan.Load()
	if p == nil {
		p = c.build(t)
		known.plan.Store(p)
	}
	return p
}

// build builds the plan of the struct type t.
func (c encConfig) build(t reflect.Type) *encPlan {
	own := c.fields(t)
	p := &encPlan{typ: t, addr: typeAddr(t), ptr: nilPointer(t), unboxed: heldAsItself(t)}
	p.fields = make([]encField, 0, len(own))
	if c.takeIn(p, own, nil, new(int)); cap(p.fields) > len(own) {
		p.fields = slices.Clone(p.fields) // without the room that they needed meanwhile
	}
	keys := keySet{few: make([]string, 0, min(len(own), maxFewKeys))}
	p.freshKeys = c.writeEachKeyOnce(own, false, &keys)
	setAlone(p.fields)
	numbers := 0
	for i := range p.fields {
		f := &p.fields[i]
		p.reflects = p.reflects || f.shape == shapeOther
		if f.omitEmpty || f.isStruct() || f.leadsOn(f.hidden) {
			continue
		}
		p.always++
		if f.shape == shapeScalar && f.short() {
			numbers++
		}
	}
	if p.freshKeys && numbers > 2 && keys.many == nil {
		p.keys = keys.few
	}
	return p
}

// setAlone sets encField.alone of the fields of a plan. The text of a number does not wait
// for others past a field that the caller's code can encode.
func setAlone(fields []encField) {
	var number *encField // the last one
	n := 0               // how many can share since such a field
	for i := range fields {
		f := &fields[i]
		switch {
		case f.shape == shapeOther:
			if n == 1 {
				number.alone = true
			}
			n = 0
		case f.shape == shapeSlice || f.shape == shapePointers:
			n += 2 // or more, or none
		case f.short() && f.shape != shapeStruct:
			n++
			number = f
		}
	}
	if n == 1 {
		number.alone = true
	}
}

// maxNested is how many nested structs a plan looks into for the fields that it takes in, and
// for their keys. A few levels can hold a great many, and Encode may never come to one of them.
const maxNested = 256

// takeIn adds fields to p.fields and p.scratch. They are those of the struct that p is for,
// or of in, a struct that lies in that. In place of one that is flat, takeIn adds the fields of
// that. It reports whether the struct whose fields it is given is flat: whether it has only
// what goes by the offset and what has an encoder. There is no error then, which would name
// the struct. A pointer to a struct can lead to one, also if the struct has an encoder, since
// that does not get what is hidden. nested counts the structs that lie in the one that p is
// for.
func (c encConfig) takeIn(p *encPlan, fields []encField, in *encField, nested *int) (flat bool) {
	flat = true
	for _, f := range fields {
		if in != nil {
			f.offset += in.offset
			f.hidden, f.hides = f.hidden || in.hides, f.hides || in.hides
			if f.other != nil {
				other := *f.other
				other.in, other.plain, other.list = in, other.plain && !f.hidden, other.list && !f.hidden
				f.other = &other
			}
		}
		if f.isStruct() {
			n, inner := len(p.fields), f
			if *nested++; *nested <= maxNested && c.takeIn(p, c.fields(f.typ), &inner, nested) {
				continue
			}
			p.fields = p.fields[:n]
		} else if f.short() {
			p.scratch++
		}
		flat = flat && (f.shape < shapeStruct || f.shape == shapeOther && f.other.ptr != nil && !f.other.recurseStructPtr)
		p.fields = append(p.fields, f)
	}
	return flat
}

// writeEachKeyOnce reports whether to encode the fields of a struct writes no key that is
// in keys, and none twice, with those of the structs that it holds or points to. It adds
// them to keys. hidden is set for a struct that lies in an unexported field.
//
// It ends for a type that leads back to itself, as the pointer that does so is
// written under its name each time. Of more structs than maxNested it reports false.
func (c encConfig) writeEachKeyOnce(fields []encField, hidden bool, keys *keySet) bool {
	for i := range fields {
		f := &fields[i]
		t := f.typ
		if !f.isStruct() {
			if !keys.add(f.name) {
				return false
			}
			if !f.leadsOn(hidden || f.hidden) {
				continue
			}
			t = t.Elem()
		}
		if keys.nested++; keys.nested > maxNested || !c.writeEachKeyOnce(c.fields(t), hidden || f.hides, keys) {
			return false
		}
	}
	return true
}

// fields returns the fields of the struct type t in order, each as itself.
func (c encConfig) fields(t reflect.Type) []encField {
	fields := sharedEncTypes.get(c.tag, t).fields
	if len(c.custom) == 0 {
		return fields
	}
	shared := true
	for i := range fields {
		if !c.concerns(fields[i].typ) {
			continue
		}
		if shared {
			fields, shared = slices.Clone(fields), false
		}
		c.shape(&fields[i])
	}
	return fields
}

// has reports whether the caller has registered an encoder for t. That can be nil, and
// then no other is taken.
func (c encConfig) has(t reflect.Type) bool {
	_, ok := c.custom[t]
	return ok
}

// concerns reports whether the caller has registered an encoder for t, for the elements of
// such a slice, or for what those or t point to.
func (c encConfig) concerns(t reflect.Type) bool {
	if t.Kind() == reflect.Slice && !c.has(t) {
		t = t.Elem()
	}
	return c.has(encodedAs(t, c.custom))
}

// shape sets how to encode f, which has its type.
func (c encConfig) shape(f *encField) {
	t, elem := f.typ, f.typ
	f.shape, f.other = shapeScalar, nil
	switch t.Kind() {
	case reflect.Pointer:
		elem, f.shape = t.Elem(), shapePointer
	case reflect.Slice:
		elem, f.shape = t.Elem(), shapeSlice
	}
	f.kind = uint8(elem.Kind()) //nolint:gosec // G115 - a kind fits
	switch {
	case c.has(t) || c.has(elem):
	case f.shape == shapePointer && elem.Kind() == reflect.Struct:
		f.shape = shapeStruct
		return
	case getBuiltinConverter(elem.Kind()) != nil:
		return
	case f.shape == shapeSlice && elem.Kind() == reflect.Pointer && !c.has(elem.Elem()) && getBuiltinConverter(elem.Elem().Kind()) != nil:
		f.shape, f.kind = shapePointers, uint8(elem.Elem().Kind()) //nolint:gosec // G115 - a kind fits
		return
	}
	other := &encOther{
		enc: typeEncoder(t, c.custom),
		recurseStructPtr: t.Kind() == reflect.Pointer &&
			elem.Kind() == reflect.Struct &&
			!c.has(t),
		scratchSafe: scratchSafeEncoder(t, c.custom),
	}
	if other.enc != nil {
		if t.Kind() == reflect.Struct && t.Implements(zeroerType) {
			other.zero, _ = reflect.TypeAssert[zeroer](reflect.Zero(reflect.PointerTo(t)))
		}
	} else {
		switch t.Kind() {
		case reflect.Struct:
			other.isStruct = true
		case reflect.Slice:
			other.elemEnc = typeEncoder(elem, c.custom)
			other.elemPtrNil = other.elemEnc == nil && elem.Kind() == reflect.Pointer
			if other.elemEnc != nil && elem.Kind() == reflect.Pointer && !c.has(elem) {
				if other.elemPtr = nilPointer(elem.Elem()); other.elemPtr != nil {
					other.behind = typeEncoder(elem.Elem(), c.custom)
				}
			}
		case reflect.Pointer:
			other.nilAsNull = true
		}
		switch t.Kind() {
		case reflect.Map, reflect.Slice, reflect.Array, reflect.Interface, reflect.Pointer:
			if other.elemEnc == nil && !other.recurseStructPtr {
				other.err = errNoEncoder(t)
			}
		}
	}
	if other.enc != nil || other.elemEnc != nil {
		other.ptr, other.val, other.itself = nilPointer(t), reflect.Zero(t).Interface(), heldAsItself(t)
		other.plain = other.enc != nil && other.ptr != nil && !f.hidden && !f.omitEmpty && !other.scratchSafe
		other.list = other.enc == nil && other.ptr != nil && !f.hidden
	}
	f.kind, f.shape, f.other = uint8(reflect.Invalid), shapeOther, other
	if k := t.Kind(); k == reflect.Pointer || other.enc != nil && getBuiltinConverter(k) != nil {
		f.kind = uint8(k) //nolint:gosec // G115 - a kind fits
	}
}

// errNoEncoder returns the error for a field that no encoder takes. what is its value or
// type.
func errNoEncoder(what any) error {
	return fmt.Errorf("schema: encoder not found for %v", what)
}

// maxFewKeys is how many keys a keySet searches one by one.
const maxFewKeys = 32

// keySet is a set of keys. Mostly they are few, and searched faster than put in a map.
type keySet struct {
	few    []string
	many   map[string]struct{} // all of them, once there are more
	nested int                 // how many nested structs they are from
}

// add adds key and reports whether it was not there.
func (s *keySet) add(key string) bool {
	if s.many == nil {
		if slices.Contains(s.few, key) {
			return false
		}
		if len(s.few) < maxFewKeys {
			s.few = append(s.few, key)
			return true
		}
		s.many = make(map[string]struct{}, 2*maxFewKeys)
		for _, k := range s.few {
			s.many[k] = struct{}{}
		}
	}
	n := len(s.many)
	s.many[key] = struct{}{}
	return len(s.many) > n
}

// encTypes holds what encoders without registered encoders know of struct types, for all
// encoders to share. To find it out takes many times as long as to encode a struct, and a
// program can have many encoders, or make one for each struct.
type encTypes struct {
	mu    sync.RWMutex
	types map[encKey]*encType
	max   int // how many go in
}

type encKey struct {
	tag string
	typ reflect.Type
}

type encType struct {
	fields []encField // as encConfig.fields returns them
	plan   atomic.Pointer[encPlan]
}

// sharedEncTypes is the encTypes of all encoders. What it holds stays for the life of the
// process. The types and tags of a program are few, but one that makes them at run time can
// have any number. Past the bound, an encoder finds out for itself.
var sharedEncTypes = encTypes{max: 4096}

// get returns what is known of the struct type t with the alias tag.
func (s *encTypes) get(tag string, t reflect.Type) *encType {
	key := encKey{tag, t}
	s.mu.RLock()
	known := s.types[key]
	s.mu.RUnlock()
	if known != nil {
		return known
	}
	found := &encType{fields: encFields(tag, t)}
	s.mu.Lock()
	defer s.mu.Unlock()
	if known = s.types[key]; known != nil {
		return known
	}
	if len(s.types) >= s.max {
		return found
	}
	if s.types == nil {
		s.types = make(map[encKey]*encType)
	}
	key.tag = strings.Clone(tag) // the caller's can lie in a buffer that it reuses
	s.types[key] = found
	return found
}

// encFields finds the fields of the struct type t for encTypes.
func encFields(tag string, t reflect.Type) []encField {
	fields := make([]encField, 0, t.NumField())
	for i := range t.NumField() {
		sf := t.Field(i)
		name, opts := fieldAlias(sf, tag)
		if name == "-" {
			continue
		}
		f := encField{
			name:      name,
			typ:       sf.Type,
			offset:    sf.Offset,
			idx:       i,
			omitEmpty: opts.Contains("omitempty"),
			hidden:    !sf.IsExported(),
			hides:     !sf.IsExported() && !sf.Anonymous,
		}
		encConfig{}.shape(&f)
		fields = append(fields, f)
	}
	return fields
}
