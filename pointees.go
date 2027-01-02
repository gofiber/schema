package schema

import (
	"cmp"
	"errors"
	"reflect"
	"slices"
	"unsafe"
)

// The required groups of a struct stop at a named pointer to a struct too, because the keys
// choose whether it is set. A struct that a key names a field of must satisfy its own
// required groups, as an element of a slice must. Few types have such a pointer, so its
// keys are looked at once more after the decode, and the decode itself does not keep count.

// pointeeBytes is what a struct behind a pointer that a key names counts toward
// maxAllocBytes, beyond its identity.
const pointeeBytes = 2*unsafe.Sizeof(pointee{}) + elementIndexBytes

// pointee is the required state of a struct behind a named pointer.
type pointee struct {
	id       string // as that of an element, but it ends with the pointer's field
	checks   []requiredGroup
	provided []uint64 // bit i&63 of word i>>6 is for checks[i]
	emptied  []uint64 // the same for those that a key without a value zeroed, with ZeroEmpty
}

// settle records what a key with values settles of the check at g. A map has no order, so if one key provides a field
// that another one zeroes, the field itself tells which of them came last.
func (p *pointee) settle(g int, hit requiredHit, values []string, zeroEmpty bool) {
	bit := uint64(1) << (g & 63)
	hit.settle(&p.provided[g>>6], bit, values, false)
	if kept := bit; zeroEmpty {
		hit.settle(&kept, bit, values, true)
		p.emptied[g>>6] |= bit &^ kept
	}
}

// pointsTo returns the struct that f, a named pointer, points to, or nil for any other field,
// and for one that is decoded as a whole.
func (f *fieldInfo) pointsTo() reflect.Type {
	if f.typ.Kind() != reflect.Pointer || f.typ.Elem().Kind() != reflect.Struct || f.isAnonymous || f.whole {
		return nil
	}
	return f.typ.Elem()
}

// checksPointees reports whether a key can name, from info, a field of a struct behind a
// named pointer that has required groups. It is worked out when first asked.
func (info *structMeta) checksPointees() bool {
	switch info.pointeesChecked.Load() {
	case 1:
		return false
	case 2:
		return true
	}
	found := info.by.reachesCheckedPointee(info, map[reflect.Type]bool{})
	if found {
		info.pointeesChecked.Store(2)
	} else {
		info.pointeesChecked.Store(1)
	}
	return found
}

// reachesCheckedPointee is checksPointees for the structs not yet in seen.
func (c *cache) reachesCheckedPointee(info *structMeta, seen map[reflect.Type]bool) bool {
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
			t = f.elemStruct
		}
		if t == nil || t.Kind() != reflect.Struct {
			continue
		}
		below := c.get(t).structMeta
		if f.pointsTo() != nil && len(below.requiredGroups) > 0 || c.reachesCheckedPointee(below, seen) {
			return true
		}
	}
	return false
}

// pointeeChecks returns the required groups of info's struct as a pointee. Those that require
// a pointee of the same struct in turn are left out, as no finite input satisfies them.
func (info *structMeta) pointeeChecks() []requiredGroup {
	return slices.DeleteFunc(slices.Clone(info.requiredGroups), func(g requiredGroup) bool {
		return info.by.requiresPointee(g.field, info.typ, map[reflect.Type]bool{})
	})
}

// requiresPointee reports whether the required field f points to the struct to, or to or
// holds a list of one that requires such a pointer.
func (c *cache) requiresPointee(f *fieldInfo, to reflect.Type, seen map[reflect.Type]bool) bool {
	t := cmp.Or(f.pointsTo(), f.elemStruct)
	switch {
	case t == nil:
		return false
	case t == to && f.elemStruct == nil:
		return true
	case seen[t]:
		return false
	}
	seen[t] = true
	return slices.ContainsFunc(c.get(t).requiredGroups, func(g requiredGroup) bool { return c.requiresPointee(g.field, to, seen) })
}

// missingInPointees returns err, which the decode of the keys into dst came to, with an error
// added for each required field that no key provides in a struct behind a named pointer that
// a key names a field of.
func (d *Decoder) missingInPointees(info *structInfo, dst any, values map[string][]string, err error) (joined error) {
	var errs MultiError
	if err != nil && !errors.As(err, &errs) {
		return err
	}
	defer recoverError(&joined)

	var grow growTracker
	var order []*pointee
	byID := map[string]*pointee{}
	checks := map[reflect.Type][]requiredGroup{}
	for key, sent := range values {
		parts, err := d.cache.partsOf(key, info, 0)
		if err != nil {
			continue // the decode reported it
		}
		t := info.typ
		var id []byte
		for i := range parts {
			hops := parts[i].hops
			for n := range hops {
				var field *fieldInfo
				for _, x := range hops[n].index {
					field = ownField(d.cache.get(t), x)
					t = indirectType(field.typ)
				}
				id = appendFieldID(id, hops[n].index)
				if n == len(hops)-1 || field.pointsTo() == nil {
					continue
				}
				if _, ok := checks[t]; !ok {
					checks[t] = d.cache.get(t).pointeeChecks()
				}
				if len(checks[t]) == 0 {
					continue
				}
				p := byID[string(id)]
				if p == nil {
					words := (len(checks[t]) + 63) >> 6
					p = &pointee{id: string(id), checks: checks[t], provided: make([]uint64, words), emptied: make([]uint64, words)}
					if err := grow.charge(1, pointeeBytes+2*uintptr(len(id))+16*uintptr(words)); err != nil {
						return appendError(errs, key, err)
					}
					byID[p.id], order = p, append(order, p)
				}
				for g := range p.checks {
					if leads, _, whole := hopsLeadTo(hops[n+1:], p.checks[g].index); leads {
						p.settle(g, p.checks[g].settledBy(whole && i == len(parts)-1), sent, d.zeroEmpty)
					}
				}
			}
			if i == len(parts)-1 || parts[i].index > d.maxSize {
				break
			}
			id = appendIndex(append(id, 0), parts[i].index)
			t = indirectType(t.Elem())
		}
	}

	root := reflect.ValueOf(dst).Elem()
	for _, p := range order {
		v := elementMadeValue(root, p.id)
		if !v.IsValid() {
			continue // the key that names it was refused, or dropped
		}
		for g := range p.checks {
			check := &p.checks[g]
			if p.provided[g>>6]&(1<<(g&63)) != 0 && fieldReachable(v, check.index, check.field.whole) &&
				(p.emptied[g>>6]&(1<<(g&63)) == 0 || !v.FieldByIndex(check.index).IsZero()) {
				continue
			}
			key := elementName(d.cache, info, p.id) + "." + check.key
			if len(errs) > 0 && grow.charge(1, uintptr(len(key))+elementErrorBytes) != nil {
				return errs
			}
			errs = appendError(errs, key, EmptyFieldError{Key: key})
		}
	}
	if len(errs) > 0 {
		return errs
	}
	return nil
}

// groupValues returns the values of each key.
func groupValues(keys, values []string) map[string][]string {
	grouped := make(map[string][]string, len(keys))
	for i, key := range keys {
		grouped[key] = append(grouped[key], values[i])
	}
	return grouped
}
