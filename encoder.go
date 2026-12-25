package schema

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"strconv"
	"sync"
	"sync/atomic"
	"unsafe"

	utils "github.com/gofiber/utils/v2"
)

type encoderFunc func(reflect.Value) string

// errNotStruct is returned by Encode for invalid sources. It is a package
// variable so that the check does not allocate on every call.
var errNotStruct = errors.New("schema: interface must be a struct")

// errNilDst is returned by Encode when the destination map is nil. Without the
// check, the first map assignment would panic.
var errNilDst = errors.New("schema: dst map must not be nil")

// maxScratchValueLen bounds the values stored in encode's shared scratch array.
// It caps how much data a surviving dst entry can keep reachable after the
// caller deletes neighboring keys. Only strings allocated by this package's own
// formatters are eligible (see encOther.scratchSafe), so the cap covers the
// string data as well as the headers.
const maxScratchValueLen = 64

// Encoder encodes values from a struct into url.Values.
type Encoder struct {
	l      sync.RWMutex // guards config
	config encConfig
	// encCache caches the encoding plan of each struct type
	// (map[reflect.Type]*encPlan), so that tags are parsed and encoder
	// functions resolved once per type and not on every Encode call.
	encCache sync.Map
	// encGen is config.gen, for lookups to read without the lock. It is set before a
	// configuration change clears encCache. structInfo does not store a plan if it is
	// not of that generation any more, so a build racing a reconfiguration cannot put
	// a stale plan back after the clear.
	encGen atomic.Uint64
	// encSlots is a cache in front of encCache in which a type takes one of two
	// slots, indexed like cache.slots.
	encSlots [typeCacheSlots]atomic.Pointer[encPlan]
	// encRoots finds the plan of a struct by the type of what holds or points to
	// it, a source or a field. It is written under l, and holds only plans of the
	// current generation.
	encRoots typeTable[encRoot]
}

// encRoot is what Encoder.encRoots knows of a struct type or one that points to it.
type encRoot struct {
	plan    *encPlan
	pointer bool
}

// NewEncoder returns a new Encoder with defaults.
func NewEncoder() *Encoder {
	return &Encoder{config: encConfig{tag: "schema"}}
}

// Encode encodes a struct into map[string][]string.
//
// Intended for use with url.Values.
//
// If the struct leads back to itself through pointers, Encode returns an error
// and leaves dst partly filled.
func (e *Encoder) Encode(src any, dst map[string][]string) (err error) {
	if dst == nil {
		return errNilDst
	}

	// Catch panics from reflection or user-registered encoders and return
	// them as an error instead of crashing the caller, mirroring Decode.
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(error); ok {
				err = e
			} else {
				err = fmt.Errorf("schema: panic while encoding: %v", r)
			}
		}
	}()

	plan, pointer := e.root(reflect.TypeOf(src))
	if plan == nil {
		return errNotStruct
	}
	base := dataWord(&src)
	switch {
	case !pointer:
		if plan.unboxed {
			base = unsafe.Pointer(&[1]unsafe.Pointer{base})
		}
	case plan.ptr == nil:
		base = *(*unsafe.Pointer)(base)
	}
	if base == nil {
		return errNotStruct
	}
	// Not set in one literal, which would be put together elsewhere and copied.
	var st encodeState
	st.room, st.gen = plan.scratch, plan.gen
	st.look = len(dst) == 0
	st.fresh = plan.freshKeys && (st.look || plan.newTo(dst))
	var v reflect.Value
	if plan.reflects && !pointer {
		v = reflect.ValueOf(src)
	}
	if n := st.scalars(plan.fields, &v, base, dst); n < len(plan.fields) {
		err = e.encode(plan, n, v, base, dst, &st)
	}
	st.texts.finish()
	return err
}

// nilPointer returns a nil pointer to the type t for valueAt. It is nil itself if an
// interface holds such pointers in another way than others (see heldAsItself).
func nilPointer(t reflect.Type) any {
	ptr := reflect.PointerTo(t)
	if !heldAsItself(ptr) {
		return nil
	}
	return reflect.Zero(ptr).Interface()
}

// heldAt returns the value at p, of the type of val, as one that an interface holds: it cannot
// be addressed. itself is what heldAsItself says of the type.
func heldAt(val any, itself bool, p unsafe.Pointer) reflect.Value {
	if itself {
		p = *(*unsafe.Pointer)(p)
	}
	return reflect.ValueOf(withData(val, p))
}

// RegisterEncoder registers a converter for encoding a custom type.
func (e *Encoder) RegisterEncoder(value any, encoder func(reflect.Value) string) {
	e.reconfigure(func(c *encConfig) {
		custom := make(map[reflect.Type]encoderFunc, len(c.custom)+1)
		maps.Copy(custom, c.custom)
		custom[reflect.TypeOf(value)] = encoder
		c.custom = custom
	})
}

// SetAliasTag changes the tag used to locate custom field aliases.
// The default tag is "schema".
func (e *Encoder) SetAliasTag(tag string) {
	e.reconfigure(func(c *encConfig) { c.tag = tag })
}

// reconfigure changes the configuration, which starts a new generation, and drops the plans
// of the one before.
func (e *Encoder) reconfigure(change func(c *encConfig)) {
	e.l.Lock()
	defer e.l.Unlock()
	change(&e.config)
	e.config.gen++
	e.encGen.Store(e.config.gen)
	e.encCache.Clear()
	for i := range e.encSlots {
		e.encSlots[i].Store(nil)
	}
	e.encRoots.clear()
}

// root returns the plan of t, a struct type or that of a pointer to one, and which it
// is. The plan is nil for any other type, and for none.
func (e *Encoder) root(t reflect.Type) (plan *encPlan, pointer bool) {
	addr := typeAddr(t)
	if r := e.encRoots.find(addr); r != nil {
		return r.plan, r.pointer
	}
	if t == nil {
		return nil, false
	}
	if pointer = t.Kind() == reflect.Pointer; pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil, false
	}
	plan = e.structInfo(t)
	e.l.Lock()
	if e.config.gen == plan.gen {
		e.encRoots.add(addr, encRoot{plan: plan, pointer: pointer})
	}
	e.l.Unlock()
	return plan, pointer
}

// structInfo returns the cached encoding plan for struct type t, building it on
// first use. The plan has the generation of the configuration it is built from,
// which is checked around the cache store, so a build racing a reconfiguration
// cannot insert a stale plan.
func (e *Encoder) structInfo(t reflect.Type) *encPlan {
	gen := e.encGen.Load()
	addr := typeAddr(t)
	slot := &e.encSlots[addrSlot(addr)]
	cur := slot.Load()
	if cur != nil && cur.addr == addr && cur.gen == gen {
		return cur
	}
	slot2 := &e.encSlots[addrSlot2(addr)]
	cur2 := slot2.Load()
	if cur2 != nil && cur2.addr == addr && cur2.gen == gen {
		return cur2
	}
	if cached, ok := e.encCache.Load(t); ok {
		// Ignore plans built under an older configuration; fall through and
		// rebuild (the fresh plan overwrites the stale entry).
		if p := cached.(*encPlan); p.gen == gen {
			claimPlanSlot(slot, cur, slot2, cur2, p)
			return p
		}
	}
	e.l.RLock()
	config := e.config
	e.l.RUnlock()
	p := new(encPlan)
	*p = *config.plan(t)
	p.gen = config.gen
	// Don't cache a plan whose inputs (tag, registered encoders) changed
	// while it was being built; the next call rebuilds it fresh. Even if a
	// stale plan slips in after the clear, its generation tag keeps it from
	// ever being served.
	if e.encGen.Load() == p.gen {
		e.encCache.Store(t, p)
		claimPlanSlot(slot, cur, slot2, cur2, p)
	}
	return p
}

// claimPlanSlot stores p in slot, unless cur, the plan it held, is a live one
// of another type. In that case it tries slot2 and cur2 in the same way. As
// with claimSlot, types sharing a slot don't evict each other, and a type
// racing itself takes one slot.
func claimPlanSlot(slot *atomic.Pointer[encPlan], cur *encPlan, slot2 *atomic.Pointer[encPlan], cur2, p *encPlan) {
	if cur == nil || cur.gen < p.gen {
		slot.CompareAndSwap(cur, p)
	} else if cur2 == nil || cur2.gen < p.gen {
		slot2.CompareAndSwap(cur2, p)
	}
}

// zeroer is the optional method a type can provide to decide, for omitempty,
// whether a value of it counts as empty.
type zeroer interface{ IsZero() bool }

var zeroerType = reflect.TypeFor[zeroer]()

// isZeroAt returns what IsZero says of the value of the field's at p. With reflect, each
// value would take a look for the method.
func (o *encOther) isZeroAt(p unsafe.Pointer) bool {
	zero := o.zero
	(*[2]unsafe.Pointer)(unsafe.Pointer(&zero))[1] = p // as in withData
	return zero.IsZero()
}

// isZeroValue is isZero for v, a value of the field's, but knows whether a struct has an
// IsZero method.
func (o *encOther) isZeroValue(v reflect.Value) bool {
	if v.Kind() != reflect.Struct || o.zero != nil {
		return isZero(v)
	}
	for i := 0; i < v.NumField(); i++ {
		if !isZero(v.Field(i)) {
			return false
		}
	}
	return true
}

func isZero(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Func:
	case reflect.Map, reflect.Slice:
		return v.IsNil() || v.Len() == 0
	case reflect.Array:
		for i := 0; i < v.Len(); i++ {
			if !isZero(v.Index(i)) {
				return false
			}
		}
		return true
	case reflect.Struct:
		if v.CanInterface() {
			if iz, ok := reflect.TypeAssert[interface{ IsZero() bool }](v); ok {
				return iz.IsZero()
			}
		}
		for i := 0; i < v.NumField(); i++ {
			if !isZero(v.Field(i)) {
				return false
			}
		}
		return true
	}
	// Compare other types directly:
	return v.IsZero()
}

// cycleError is what Encode panics with to end at a pointer cycle. The loop
// over fields would collect a returned error and go on.
type cycleError struct {
	via reflect.Type // the type of the pointer
}

func (e *cycleError) Error() string {
	return "schema: encountered a cycle via " + e.via.String()
}

// startDetectingCyclesAfter is how many struct pointers deep encode goes
// before it looks for a cycle, as in encoding/json.
const startDetectingCyclesAfter = 1000

// encodeState is what a call of Encode keeps while it goes through the structs, besides
// dst. With that in it, the map would have to be on the heap, since shared goes there.
type encodeState struct {
	// shared is an array for the values of one key each, whose first left entries are
	// unused. Single short package-allocated values of keys that are new to dst share
	// it instead of allocating a 1-element slice each. Each entry is capped, so later
	// appends cannot overwrite a neighbor. Caller-derived strings (string fields,
	// custom encoders) and long values get their own independently collectible slice,
	// so a surviving entry cannot keep a deleted neighbor's allocation alive.
	shared *string
	left   int
	room   int // how long to make shared
	// seen has the struct pointers encode is inside of, past a depth.
	seen  map[seenPtr]struct{}
	depth int
	gen   uint64 // of the plan that fresh is taken from
	// fresh is set if each key that is written is new to dst. Otherwise look tells
	// whether to look each up, as most still are.
	fresh, look bool
	texts       numberTexts
}

// array returns a new array for shared and left.
func (st *encodeState) array() (shared *string, left int) {
	// The plan that room is from can count no value where one is after all, if the
	// encoder has been reconfigured since.
	left = max(st.room, 1)
	return unsafe.SliceData(make([]string, left)), left
}

// add adds s to the values of key. It can share an array with others if short is set.
func (st *encodeState) add(dst map[string][]string, key, s string, short bool) {
	switch {
	case short && len(s) <= maxScratchValueLen && (st.fresh || st.look && dst[key] == nil):
		if st.left == 0 {
			st.shared, st.left = st.array()
		}
		st.left--
		at := (*[1]string)(unsafe.Add(unsafe.Pointer(st.shared), uintptr(st.left)*unsafe.Sizeof(s)))
		at[0] = s
		dst[key] = at[:]
	case st.fresh:
		dst[key] = []string{s}
	default:
		st.texts.finish() // append can copy what is there
		dst[key] = append(dst[key], s)
	}
}

// ahead has to be called ahead of code of the caller's, an encoder or a method. That can
// look at dst, or panic. It returns what after has to be given then.
func (st *encodeState) ahead(dst map[string][]string) (keys int) {
	st.texts.finish()
	return len(dst)
}

// after has to be called after code of the caller's. That can write to dst, which shows
// unless it takes out as many keys.
func (st *encodeState) after(dst map[string][]string, keys int) {
	if len(dst) != keys {
		st.fresh = false
	}
}

// seenPtr tells a struct from its first field, which has the same address, by the type of
// the pointer to it.
type seenPtr struct {
	p unsafe.Pointer
	t reflect.Type
}

// enter records that encode goes into the struct at p, which a pointer of type via leads
// to, past the depth where it starts to look for cycles. It returns the key to delete on
// leaving the struct.
func (st *encodeState) enter(p unsafe.Pointer, via reflect.Type) seenPtr {
	key := seenPtr{p, via}
	if _, ok := st.seen[key]; ok {
		st.texts.finish()
		panic(&cycleError{via: via})
	}
	if st.seen == nil {
		st.seen = map[seenPtr]struct{}{}
	}
	st.seen[key] = struct{}{}
	return key
}

// encode encodes the fields from n on of the struct at base, which plan is for. scalars has
// returned n. v is invalid, or it holds the struct if that cannot be addressed or lies in an
// unexported field, which shows to the caller's encoders.
func (e *Encoder) encode(plan *encPlan, n int, v reflect.Value, base unsafe.Pointer, dst map[string][]string, st *encodeState) error {
	var errs MultiError
	for n < len(plan.fields) {
		f := &plan.fields[n]
		p := unsafe.Add(base, f.offset)
		switch {
		case f.shape == shapeStruct:
			var to reflect.Value
			if f.hides || v.IsValid() && !v.CanInterface() {
				to = f.of(plan.value(v, base)).Elem()
			}
			errs = e.into(errs, f, to, *(*unsafe.Pointer)(p), dst, st)
		case f.other.isStruct && !f.hides && !v.IsValid():
			errs = e.into(errs, f, v, p, dst, st)
		case f.other.err != nil && !f.other.elemPtrNil:
			errs = setError(errs, f.typ.String(), f.other.err)
		default:
			errs = e.encodeByType(errs, f, f.of(plan.value(v, base)), p, dst, st)
		}
		if n++; n < len(plan.fields) {
			n += st.scalars(plan.fields[n:], &v, base, dst)
		}
	}
	if len(errs) > 0 {
		return errs
	}
	return nil
}

// scalars encodes the first of the fields of the struct at base, up to one that it leaves to
// encode: a pointer to a struct that is not nil, or what other leaves. It returns how many
// those are. v is as for encode.
//
// It is apart from encode so that its loop has few variables to save around each call.
func (st *encodeState) scalars(fields []encField, v *reflect.Value, base unsafe.Pointer, dst map[string][]string) int {
	n := len(fields)
	for i := range fields {
		f := &fields[i]
		p, kind := unsafe.Add(base, f.offset), reflect.Kind(f.kind)
		if f.shape != shapeScalar || f.omitEmpty {
			if f.shape == shapeSlice {
				if s := (*unsafeSlice)(p); s.len > 0 || !f.omitEmpty {
					dst[f.name] = st.texts.of(s.data, s.len, kind)
				}
				continue
			}
			if f.shape == shapeOther {
				if o := f.other; o.plain && (!v.IsValid() || v.CanInterface()) {
					// As other does, but with fewer calls. Those would take longer than
					// most else here.
					var value reflect.Value
					if v.IsValid() {
						value = heldAt(o.val, o.itself, p)
					} else {
						value = reflect.ValueOf(withData(o.ptr, p)).Elem()
					}
					keys := st.ahead(dst)
					s := o.enc(value)
					if st.after(dst, keys); st.fresh {
						dst[f.name] = []string{s}
					} else {
						dst[f.name] = append(dst[f.name], s)
					}
					continue
				}
				if f.other.list && (!v.IsValid() || v.CanInterface()) {
					st.list(f, reflect.Value{}, p, dst)
					continue
				}
				if st.other(f, v, false, p, dst) {
					continue
				}
				n = i
				break
			}
			if f.shape == shapePointers {
				if s := (*unsafeSlice)(p); s.len > 0 || !f.omitEmpty {
					dst[f.name] = st.texts.ofPointers(s.data, s.len, kind)
				}
				continue
			}
			if f.shape == shapeScalar {
				if zeroScalar(p, kind) {
					continue
				}
			} else if p = *(*unsafe.Pointer)(p); p == nil {
				if f.omitEmpty {
					continue
				}
			} else if f.shape == shapeStruct {
				n = i
				break
			}
		}
		if kind == reflect.String {
			text := "null"
			if p != nil {
				text = *(*string)(p)
			}
			if st.fresh {
				dst[f.name] = []string{text}
			} else {
				st.texts.finish() // append can copy what is there
				dst[f.name] = append(dst[f.name], text)
			}
			continue
		}
		if !st.fresh && (!st.look || dst[f.name] != nil) {
			text := "null"
			if p != nil {
				text = numberText(p, kind)
			}
			st.texts.finish()
			dst[f.name] = append(dst[f.name], text)
			continue
		}
		if st.left == 0 {
			st.shared, st.left = st.array()
		}
		st.left--
		at := (*[1]string)(unsafe.Add(unsafe.Pointer(st.shared), uintptr(st.left)*unsafe.Sizeof("")))
		switch {
		case p == nil:
			at[0] = "null"
		case f.alone:
			at[0] = numberText(p, kind)
		default:
			st.texts.set(&at[0], p, kind)
		}
		if len(at[0]) > maxScratchValueLen {
			dst[f.name] = []string{at[0]}
			at[0] = ""
			st.left++
			continue
		}
		dst[f.name] = at[:]
	}
	return n
}

// other encodes the field f of shapeOther, which is at p, if it or its elements have an
// encoder, or if it takes none: one to omit, a nil pointer, or an empty list of pointers. It
// reports whether it did. v is as for encode, to which other leaves the values of what is
// unexported. If own is set, v is the field's value, and other takes that as well.
func (st *encodeState) other(f *encField, v *reflect.Value, own bool, p unsafe.Pointer, dst map[string][]string) bool {
	o := f.other
	switch {
	case f.omitEmpty && f.empty(p):
		return true
	case o.nilAsNull && *(*unsafe.Pointer)(p) == nil:
		st.add(dst, f.name, "null", true) // static data, which is always scratch-safe
		return true
	case o.elemPtrNil && (*unsafeSlice)(p).len == 0:
		if !f.omitEmpty {
			dst[f.name] = []string{}
		}
		return true
	case !own && (o.ptr == nil || f.hidden || v.IsValid() && !v.CanInterface()):
		return false
	case o.enc == nil:
		var list reflect.Value
		if own {
			list = *v
		}
		st.list(f, list, p, dst)
		return true
	}
	n := st.ahead(dst)
	omit := f.omitEmpty && f.kind == uint8(reflect.Invalid)
	if omit && o.zero != nil && !own {
		if o.isZeroAt(p) {
			st.after(dst, n)
			return true
		}
		omit = false
	}
	var value reflect.Value
	switch {
	case own:
		value = *v
	case v.IsValid():
		value = heldAt(o.val, o.itself, p) // like the struct, it cannot be addressed
	default:
		value = valueAt(o.ptr, p)
	}
	if omit && o.isZeroValue(value) {
		st.after(dst, n)
		return true
	}
	s := o.enc(value)
	st.after(dst, n)
	st.add(dst, f.name, s, o.scratchSafe)
	return true
}

// list encodes the list at p, the value of the field f, whose elements have an encoder. v is
// that value too, if the encoder has to see that it is unexported, or invalid. Whether the
// struct can be addressed makes no difference to the elements of a slice.
func (st *encodeState) list(f *encField, v reflect.Value, p unsafe.Pointer, dst map[string][]string) {
	o, s := f.other, (*unsafeSlice)(p)
	if s.len == 0 {
		if !f.omitEmpty {
			dst[f.name] = []string{}
		}
		return
	}
	n := st.ahead(dst)
	values := make([]string, s.len) // which panics for more elements than there can be strings
	if o.behind != nil && !v.IsValid() {
		for i := range values {
			values[i] = "null"
			if to := (*(*[]unsafe.Pointer)(p))[i]; to != nil { // the encoder can change the list
				values[i] = o.behind(valueAt(o.elemPtr, to))
			}
		}
	} else {
		if !v.IsValid() {
			v = valueAt(o.ptr, p)
		}
		for i := range values {
			values[i] = o.elemEnc(v.Index(i))
		}
	}
	st.after(dst, n)
	dst[f.name] = values
}

// into encodes the struct at p, which the field f is or points to. v is that struct or
// invalid. into returns errs with the error of the struct.
func (e *Encoder) into(errs MultiError, f *encField, v reflect.Value, p unsafe.Pointer, dst map[string][]string, st *encodeState) MultiError {
	if v.IsValid() && v.CanAddr() && v.CanInterface() {
		v = reflect.Value{} // the address says it all, and encode relies on that
	}
	plan, pointer := e.root(f.typ)
	shared, left, room, fresh, look := st.shared, st.left, st.room, st.fresh, st.look
	var entered seenPtr
	if pointer {
		if st.depth++; st.depth > startDetectingCyclesAfter {
			entered = st.enter(p, f.typ)
		}
		// Its short values have an array of their own.
		st.shared, st.left, st.room = nil, 0, plan.scratch
	}
	// If the plan is from another configuration than those before, two structs can write
	// the same key after all.
	st.fresh = fresh && plan.gen == st.gen
	// Otherwise dst has keys by now, and to look each up costs as much as it saves.
	st.look = false
	if n := st.scalars(plan.fields, &v, p, dst); n < len(plan.fields) {
		if err := e.encode(plan, n, v, p, dst, st); err != nil {
			errs = setError(errs, plan.typ.String(), err)
		}
	}
	st.look = look
	if pointer {
		st.shared, st.left, st.room = shared, left, room
		if st.depth--; st.depth >= startDetectingCyclesAfter {
			delete(st.seen, entered)
		}
	}
	return errs
}

// encodeByType encodes v, which is at p, the value of the field f of shapeOther. It
// returns errs with the error of that.
func (e *Encoder) encodeByType(errs MultiError, f *encField, v reflect.Value, p unsafe.Pointer, dst map[string][]string, st *encodeState) MultiError {
	other := f.other

	// Encode struct pointer types if the field is a valid pointer and a struct.
	// A value read through an unexported field, at any level above, panics when
	// the struct's own encoder calls Interface on it, so it is recursed into.
	if other.recurseStructPtr && !v.IsNil() && (other.enc == nil || !v.CanInterface()) {
		return e.into(errs, f, v.Elem(), v.UnsafePointer(), dst, st)
	}

	// Encode with the encoder of the type or of its elements.
	if other.enc != nil || other.elemEnc != nil {
		st.other(f, &v, true, p, dst)
		return errs
	}

	if other.isStruct {
		return e.into(errs, f, v, p, dst, st)
	}

	// Pointer elements with no encoder: nil encodes as "null" (as historically), a
	// non-nil such element is an error.
	if other.elemPtrNil {
		st.texts.finish() // make panics for more elements than there can be strings
		values := make([]string, v.Len())
		for i := range values {
			if !v.Index(i).IsNil() {
				return setError(errs, f.typ.String(), other.err)
			}
			values[i] = "null"
		}
		dst[f.name] = values
		return errs
	}

	// A chan, func or number that no encoder takes. encode has seen to the others: a map,
	// array or interface, a non-nil pointer to an unencodable type, or a slice whose
	// element type is itself unencodable and not a pointer (e.g. []Struct), cannot be
	// encoded — historically this errored unconditionally.
	n := st.ahead(dst)
	err := errNoEncoder(v) // which can call a String method
	st.after(dst, n)
	return setError(errs, f.typ.String(), err)
}

// setError stores err under key, allocating m if it is nil. It overwrites any
// previous entry, as the encoder has always done.
func setError(m MultiError, key string, err error) MultiError {
	if m == nil {
		m = make(MultiError)
	}
	m[key] = err
	return m
}

// scratchSafeEncoder reports whether the strings typeEncoder(t, reg) outputs
// are always allocated by this package's own formatters. String fields return
// the caller's string, and custom encoders may return anything. Either could be
// a small substring aliasing a large buffer, so neither may enter the scratch.
func scratchSafeEncoder(t reflect.Type, reg map[reflect.Type]encoderFunc) bool {
	if t = encodedAs(t, reg); t == nil {
		return false
	}
	if _, ok := reg[t]; ok {
		return false
	}
	return t.Kind() != reflect.String && getBuiltinConverter(t.Kind()) != nil
}

// encodedAs returns the type whose encoder takes a value of type t: t itself, or that which
// it leads to if t is a pointer and not in reg. It is nil for pointers that lead only to
// themselves.
func encodedAs(t reflect.Type, reg map[reflect.Type]encoderFunc) reflect.Type {
	behind := t // goes half as fast as t, which it meets again in a round
	for second := false; t.Kind() == reflect.Pointer; second = !second {
		if _, ok := reg[t]; ok {
			break
		}
		if t = t.Elem(); second {
			behind = behind.Elem()
		}
		if t == behind {
			return nil
		}
	}
	return t
}

func typeEncoder(t reflect.Type, reg map[reflect.Type]encoderFunc) encoderFunc {
	if f, ok := reg[t]; ok {
		return f
	}

	if t.Kind() == reflect.Pointer {
		if encodedAs(t, reg) == nil {
			return nil
		}
		f := typeEncoder(t.Elem(), reg)
		if f == nil {
			// No encoder for the element: report unsupported instead of
			// returning a closure that would panic on non-nil values.
			// Nil handling for such fields is done by encOther.nilAsNull.
			return nil
		}
		return func(v reflect.Value) string {
			if v.IsNil() {
				return "null"
			}
			return f(v.Elem())
		}
	}
	if getBuiltinConverter(t.Kind()) == nil {
		return nil
	}
	return encodeScalar
}

// encodeScalar encodes a value of a builtin kind. Most are encoded without it, by their
// offset in a struct.
func encodeScalar(v reflect.Value) string {
	switch {
	case v.Kind() == reflect.String:
		return v.String()
	case v.Kind() == reflect.Bool:
		return strconv.FormatBool(v.Bool())
	case v.CanInt():
		return utils.FormatInt(v.Int())
	case v.CanUint():
		return utils.FormatUint(v.Uint())
	}
	return formatFloatFixed(v.Float(), v.Type().Bits())
}
