package schema

import (
	"encoding/binary"
	"reflect"
	"slices"
	"strconv"
	"sync"
	"unsafe"
)

// The required groups of a struct stop at a slice of structs, because the keys
// choose which elements it has. Each element that a key names must satisfy the
// required groups of its own struct instead. The keys below the element settle
// those as they are decoded, by the fields parsePathInfo resolved them to, so
// every spelling the decoder accepts counts, as it does for the destination.
// The groups no key provided are reported at the end under the element's name.
//
// An element that no key names, such as one a higher index leaves in between,
// is not checked.

// elementPlan is what a struct must satisfy as a slice element: its required
// groups, less those that no finite input could provide.
type elementPlan struct {
	info   *structMeta
	checks []requiredGroup
}

// elementPlan returns the plan of info's struct as a slice element. The plan
// looks at the structs of the slices that the required fields hold, and one of
// those can be info's own, so it is worked out when first asked for and not
// when the metadata is built.
func (info *structMeta) elementPlan() *elementPlan {
	if p := info.asElement.Load(); p != nil {
		return p
	}
	// A required slice of structs that leads back to the element's own struct
	// would require an element of it in turn, without end.
	endless := func(g requiredGroup) bool {
		elem := g.field.elemStruct
		return elem != nil && info.by.requiresBack(elem, info.typ, map[reflect.Type]bool{})
	}
	p := &elementPlan{info: info, checks: info.requiredGroups}
	if slices.ContainsFunc(p.checks, endless) {
		p.checks = slices.DeleteFunc(slices.Clone(p.checks), endless)
	}
	info.asElement.Store(p)
	return p
}

// requiresBack reports whether t is to, or requires, through required slices of
// structs, an element of a struct that is.
func (c *cache) requiresBack(t, to reflect.Type, seen map[reflect.Type]bool) bool {
	if t == to {
		return true
	}
	if seen[t] {
		return false
	}
	seen[t] = true
	info := c.get(t)
	for gi := range info.requiredGroups {
		if elem := info.requiredGroups[gi].field.elemStruct; elem != nil && c.requiresBack(elem, to, seen) {
			return true
		}
	}
	return false
}

// The bits of pathPart.checks.
const (
	checksHere  = 1 << iota // the element's plan holds a check
	checksBelow             // a key below the element can name one whose plan does
)

// elementChecksAt returns the pathPart.checks of a part through the slice field
// f. It has none where no key goes below an element.
func (c *cache) elementChecksAt(f *fieldInfo) uint8 {
	if f.elemStruct == nil {
		return 0
	}
	info := c.get(f.elemStruct)
	var checks uint8
	if len(info.elementPlan().checks) > 0 {
		checks |= checksHere
	}
	if info.checksElements() {
		checks |= checksBelow
	}
	return checks
}

// checksElements reports whether a key can name, from info, an element whose
// plan holds a check. It is worked out when first asked.
func (info *structMeta) checksElements() bool {
	switch info.elementsChecked.Load() {
	case 1:
		return false
	case 2:
		return true
	}
	found := info.by.reachesCheckedElements(info, map[reflect.Type]bool{})
	if found {
		info.elementsChecked.Store(2)
	} else {
		info.elementsChecked.Store(1)
	}
	return found
}

// reachesCheckedElements is checksElements for the structs not yet in seen. It
// follows the fields a path continues through, as parsePathInfo does.
func (c *cache) reachesCheckedElements(info *structMeta, seen map[reflect.Type]bool) bool {
	if seen[info.typ] {
		return false
	}
	seen[info.typ] = true
	for _, f := range info.fields {
		if f.whole || f.mapValue != nil {
			continue
		}
		t := indirectType(f.typ)
		if f.takesIndex() {
			if t = f.elemStruct; t == nil {
				continue
			}
			if len(c.get(t).elementPlan().checks) > 0 {
				return true
			}
		}
		if t.Kind() == reflect.Struct && c.reachesCheckedElements(c.get(t).structMeta, seen) {
			return true
		}
	}
	return false
}

// elementChecks holds the required state of the slice elements that the keys of
// one call name. It is taken from the pool for the first such key. The keys
// choose how many elements there are, so it and each element it records count
// toward the call's budget.
type elementChecks struct {
	elems []elementState
	ids   []byte           // the elements' identities, see appendElementID
	words []uint64         // the checks past the first 64 of the elements that have more
	plans []*elementPlan   // the elements' plans
	index map[string]int32 // elems by identity, once there are many
	last  int              // the element found last, which a key names again most often
	// plan is the plan of the elements of the slice field in planField, the one
	// a key named last.
	planField *fieldInfo
	plan      *elementPlan

	inlineElems [8]elementState
	inlineIDs   [64]byte
	inlinePlans [2]*elementPlan
}

// elementState is the required state of one element.
type elementState struct {
	// The element's identity is ids[id : id+idLen], and its plan plans[plan].
	// The words of its checks past the first 64 start at words[more].
	id, idLen, plan, more int32
	// provided holds which of the plan's first 64 checks the keys provided,
	// with bit i for plan.checks[i].
	provided uint64
}

// indexedElements is the number of elements up to which they are found one by
// one. Past it they are found through an index.
const indexedElements = 16

// What elementChecks counts toward maxAllocBytes beyond the size of what it
// holds, for each entry of its index and for each reported error, whose key
// counts on top.
const (
	elementIndexBytes = 64
	elementErrorBytes = 128
)

// markElements settles the required checks of the elements that a key names by
// the key's values. parts is what parsePathInfo resolved the key to, and *elems
// is made for the first such key. A key that cannot be recorded because the
// budget is spent is refused. An index past maxSize, which decode refuses,
// names no element, so the elements from there on are not recorded.
//
// The state is kept beside grow because the compiler would take anything kept
// in grow to go to the heap with the records, and grow with it.
func markElements(c *cache, elems **elementChecks, grow *growTracker, parts []pathPart, values []string, zeroEmpty bool, maxSize int) error {
	var buf [32]byte
	id := buf[:0]
	for i := 0; i < len(parts)-1; i++ {
		p := &parts[i]
		if p.index > maxSize {
			return nil
		}
		if p.checks == 0 {
			return nil // no element from here on holds a check, as in a sibling slice
		}
		id = appendElementID(id, p.hops, p.index)
		if p.checks&checksHere == 0 {
			continue
		}
		e := *elems
		var plan *elementPlan
		if e != nil && e.planField == p.field {
			plan = e.plan // the slice the key before named, as is common
		} else if plan = c.get(p.field.elemStruct).elementPlan(); e != nil {
			e.planField, e.plan = p.field, plan
		}
		if len(plan.checks) == 0 {
			continue // a decoder reconfigured while the call runs
		}
		if e == nil {
			if err := grow.charge(1, unsafe.Sizeof(elementChecks{})); err != nil {
				return err
			}
			e = acquireElementChecks()
			*elems = e
		}
		if err := e.element(id, plan, grow); err != nil {
			return err
		}
		e.settle(e.last, &parts[i+1], i+2 == len(parts), values, zeroEmpty)
	}
	return nil
}

// newElementChecks returns an empty elementChecks.
func newElementChecks() *elementChecks {
	e := new(elementChecks)
	e.elems, e.ids, e.plans = e.inlineElems[:0], e.inlineIDs[:0], e.inlinePlans[:0]
	return e
}

// elementChecksPool keeps the elementChecks of finished calls for later ones.
// Each is a few hundred bytes, which a call naming a checked element would
// otherwise allocate.
var elementChecksPool = sync.Pool{New: func() any { return newElementChecks() }}

// acquireElementChecks returns an empty elementChecks.
func acquireElementChecks() *elementChecks {
	e, _ := elementChecksPool.Get().(*elementChecks)
	return e
}

// release empties e, which nothing reads any more, and returns it to the pool.
// An e that outgrew its inline arrays is left to the collector with what it
// allocated, so the pool keeps no more than an ordinary call needs.
func (e *elementChecks) release() {
	if cap(e.elems) > len(e.inlineElems) || cap(e.ids) > len(e.inlineIDs) || cap(e.plans) > len(e.inlinePlans) ||
		e.words != nil || e.index != nil {
		return
	}
	clear(e.plans)
	e.elems, e.ids, e.plans = e.elems[:0], e.ids[:0], e.plans[:0]
	e.last, e.planField, e.plan = 0, nil, nil
	elementChecksPool.Put(e)
}

// appendElementID appends to id what tells the element with the index in the slice that
// hops lead to apart from the others. That is the field index chain the hops walk from
// the struct they start in, each index plus one, then a zero and the element's index.
//
// An element has this one identity whatever spelling reaches it: in another
// case, through a promoted field or its embedded struct, or with a padded
// index. The struct fields and indexes it names from the destination can be
// read back from it.
func appendElementID(id []byte, hops []pathHop, index int) []byte {
	if len(hops) == 1 && len(hops[0].index) == 1 && hops[0].index[0] < 0x7f && index < 0x80 {
		return append(id, byte(hops[0].index[0]+1), 0, byte(index)) // a field of the struct, a small index
	}
	for _, h := range hops {
		for _, x := range h.index {
			if x < 0x7f {
				id = append(id, byte(x+1))
			} else {
				id = binary.AppendUvarint(id, uint64(x)+1) // holds no zero byte
			}
		}
	}
	if index < 0x80 {
		return append(id, 0, byte(index))
	}
	return binary.AppendUvarint(append(id, 0), uint64(index))
}

// element finds the element whose identity is id, and leaves its place in last.
// If no key named the element before, it is recorded with plan first and counted
// toward grow.
func (e *elementChecks) element(id []byte, plan *elementPlan, grow *growTracker) error {
	if e.last < len(e.elems) && e.idOf(e.last) == string(id) {
		return nil
	}
	if e.index != nil {
		if i, ok := e.index[string(id)]; ok {
			e.last = int(i)
			return nil
		}
	} else {
		for i := range e.elems {
			if e.idOf(i) == string(id) {
				e.last = i
				return nil
			}
		}
	}
	// The record and its identity, twice over as the slices holding them
	// grow by doubling, an entry of the index and the words past 64 checks.
	words := (len(plan.checks) - 1) >> 6
	cost := 2*(unsafe.Sizeof(elementState{})+uintptr(len(id))+uintptr(words)*8) + elementIndexBytes
	planIndex := -1
	for i, p := range e.plans {
		if p == plan {
			planIndex = i
			break
		}
	}
	if planIndex < 0 {
		cost += 2 * unsafe.Sizeof(plan)
	}
	if err := grow.charge(1, cost); err != nil {
		return err
	}
	if planIndex < 0 {
		planIndex = len(e.plans)
		e.plans = append(e.plans, plan)
	}
	e.elems = append(e.elems, elementState{
		id: int32(len(e.ids)), idLen: int32(len(id)), plan: int32(planIndex), more: int32(len(e.words)),
	})
	e.ids = append(e.ids, id...)
	for range words {
		e.words = append(e.words, 0)
	}
	e.last = len(e.elems) - 1
	if e.index != nil {
		e.index[e.idOf(e.last)] = int32(e.last)
	} else if len(e.elems) > indexedElements {
		e.index = make(map[string]int32, 2*len(e.elems))
		for i := range e.elems {
			e.index[e.idOf(i)] = int32(i)
		}
	}
	return nil
}

// idOf returns the identity of element i. It aliases ids, which only grow, so a
// key of the index made from it stays valid.
func (e *elementChecks) idOf(i int) string {
	st := &e.elems[i]
	return unsafe.String(unsafe.SliceData(e.ids[st.id:]), int(st.idLen))
}

// word returns the word of st that holds check bit, as bit&63.
func (e *elementChecks) word(st *elementState, bit int) *uint64 {
	if bit < 64 {
		return &st.provided
	}
	return &e.words[int(st.more)+(bit-64)>>6]
}

// settle applies values to the checks of element i that a key reaches through
// part, the part that starts in the element. final tells whether that is the
// key's last.
//
// The checks are those of the plan the element was recorded with, which sized its
// words: a decoder reconfigured while the call runs can hand out another. The
// rules are the destination's, see requiredHit.settle.
func (e *elementChecks) settle(i int, part *pathPart, final bool, values []string, zeroEmpty bool) {
	st := &e.elems[i]
	plan := e.plans[st.plan]
	for bit := range plan.checks {
		check := &plan.checks[bit]
		if leads, _, whole := hopsLeadTo(part.hops, check.index); leads {
			check.settledBy(whole && final).settle(e.word(st, bit), 1<<(bit&63), values, zeroEmpty)
		}
	}
}

// missing adds to errs the checks that no key provided of each element of dst,
// the destination. It names them by the element and the check's key, as in
// "lines.0.sku". An element can miss every check its struct has, so these
// errors count toward the budget too. Past the budget the rest are left out,
// but never the first one, so the call still returns an error.
//
// An element that was never made is passed over, as nothing is required of one
// that is not there. The key that named it did not get to it. That key was
// either refused as one past the budget, which is an error of its own, or
// dropped as one below a field that cannot be set.
func (e *elementChecks) missing(c *cache, root *structInfo, dst reflect.Value, errs MultiError, grow *growTracker) MultiError {
	for i := range e.elems {
		st := &e.elems[i]
		plan := e.plans[st.plan]
		name := ""
		loaded := false
		var elem reflect.Value
		made := func() bool {
			if !loaded {
				elem, loaded = elementMadeValue(dst, e.idOf(i)), true
			}
			return elem.IsValid()
		}
		for bit := range plan.checks {
			if *e.word(st, bit)&(1<<(bit&63)) != 0 {
				// A key the decoder dropped, as its field cannot be set,
				// provides nothing: the check is missing as for any key the
				// decoder could not apply (issue #127).
				if !plan.info.requiredUnexported || !made() || fieldReachable(elem, plan.checks[bit].index, plan.checks[bit].field.whole) {
					continue
				}
			} else if !made() {
				break
			}
			if name == "" {
				name = elementName(c, root, e.idOf(i))
			}
			key := name + "." + plan.checks[bit].key
			if len(errs) > 0 && grow.charge(1, uintptr(len(key))+elementErrorBytes) != nil {
				return errs
			}
			errs = appendError(errs, key, EmptyFieldError{Key: key})
		}
	}
	return errs
}

// elementMade reports whether the element whose identity is id lies in dst, the
// destination. It says no only on finding a nil pointer or a slice too short on
// the way to the element. In any other case, even one an identity should never
// lead to, it says yes and the element is reported, because the required keys
// of an element passed over go unchecked.
func elementMade(dst reflect.Value, id string) bool {
	return elementMadeValue(dst, id).IsValid()
}

// elementMadeValue returns the value of the element whose identity is id in
// dst, or an invalid Value if the element was not made. It dereferences
// pointers at the element, so that its fields can be asked whether the decoder
// can reach them.
func elementMadeValue(dst reflect.Value, id string) reflect.Value {
	v := dst
	for i := 0; i < len(id); {
		if v.Kind() == reflect.Pointer { // to a slice, to an element, or a struct's
			if v.IsNil() {
				return reflect.Value{}
			}
			v = v.Elem()
		}
		if id[i] == 0 { // an index, into the slice the field named last holds
			index, n := uvarint(id[i+1:])
			i += 1 + n
			if v.Kind() != reflect.Slice {
				return v
			}
			if uint64(v.Len()) <= index {
				return reflect.Value{}
			}
			v = v.Index(int(index))
			continue
		}
		x, n := uvarint(id[i:])
		i += n
		if v.Kind() != reflect.Struct || x == 0 || x > uint64(v.NumField()) {
			return v
		}
		v = v.Field(int(x - 1))
	}
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return reflect.Value{}
		}
		v = v.Elem()
	}
	return v
}

// elementName returns the name errors give the element whose identity, built
// from info's struct, is id. It is the alias of each field on the way, through
// its embedded structs, and each index unpadded. Every spelling of a key thus
// names an element alike, as the destination's required keys name promoted
// fields through their embedded structs.
//
// The way is read from the types, which an identity always fits. A field the
// metadata does not hold, as after a reconfiguration of the decoder while the
// call ran, is named as Go names it.
func elementName(c *cache, info *structInfo, id string) string {
	b := make([]byte, 0, 2*len(id)+8)
	t := info.typ
	for i := 0; i < len(id); {
		if id[i] == 0 { // an index, into the slice the field named last holds
			index, n := uvarint(id[i+1:])
			b = strconv.AppendUint(append(b, '.'), index, 10)
			i += 1 + n
			t = indirectType(t).Elem() // the element, or the pointer to it
			continue
		}
		x, n := uvarint(id[i:])
		i += n
		t = indirectType(t) // through a pointer element, a named pointer or an embedded one
		field := t.Field(int(x - 1))
		name := field.Name
		if f := ownField(c.get(t), int(x-1)); f != nil {
			name = f.alias
		}
		if len(b) > 0 {
			b = append(b, '.')
		}
		b = append(b, name...)
		t = field.Type
	}
	return string(b)
}

// ownField returns the field of info's own struct at index x, or nil if the
// metadata holds none. A field promoted from an embedded struct is not one of
// its own.
func ownField(info *structInfo, x int) *fieldInfo {
	for _, f := range info.fields {
		if len(f.index) == 1 && f.index[0] == x {
			return f
		}
	}
	return nil
}

// uvarint is binary.Uvarint for a string that starts with a varint. It returns
// the value and the number of bytes read.
func uvarint(s string) (uint64, int) {
	var x uint64
	i := 0
	for ; i < len(s) && s[i] >= 0x80; i++ {
		x |= uint64(s[i]&0x7f) << (7 * i)
	}
	if i < len(s) { // the last byte, which has no high bit
		x |= uint64(s[i]) << (7 * i)
		i++
	}
	return x, i
}
