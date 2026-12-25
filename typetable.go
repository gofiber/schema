package schema

import "sync/atomic"

// minTypeSlots is how many slots a typeTable has for its first type, a power of two.
const minTypeSlots = 8

// typeTable finds what is known of a type by the address of the type's descriptor. It
// grows with the types in it, so a lookup takes about as long among hundreds of them as
// with one, and it takes no lock.
type typeTable[T any] struct {
	slots atomic.Pointer[typeSlots[T]]
}

// typeSlots is a hash table. A type has the first slot, from the one that its address leads
// to, that is not another's.
type typeSlots[T any] struct {
	// entries has a power of two slots. At least half are free, so a search ends.
	entries []atomic.Pointer[typeEntry[T]]
	taken   int
}

type typeEntry[T any] struct {
	addr  uintptr // typeAddr of the type
	known T
}

// find returns what is known of the type at addr, or nil if it is not in t. It is written
// as the compiler inlines it.
func (t *typeTable[T]) find(addr uintptr) *T {
	s := t.slots.Load()
	if s == nil {
		return nil
	}
	// Descriptors are aligned, so the last bits of their addresses are mostly the same.
	for i := addr >> 4; ; i++ {
		e := s.entries[i&uintptr(len(s.entries)-1)].Load()
		if e == nil {
			return nil
		}
		if e.addr == addr {
			return &e.known
		}
	}
}

// add puts in what is known of the type at addr, if the type is not in t yet. No other call
// of add or clear may run meanwhile.
func (t *typeTable[T]) add(addr uintptr, known T) {
	if t.find(addr) != nil {
		return
	}
	s := t.slots.Load()
	switch {
	case s == nil:
		s = &typeSlots[T]{entries: make([]atomic.Pointer[typeEntry[T]], minTypeSlots)}
	case s.taken == len(s.entries)/2:
		grown := &typeSlots[T]{entries: make([]atomic.Pointer[typeEntry[T]], 2*len(s.entries))}
		for i := range s.entries {
			if e := s.entries[i].Load(); e != nil {
				grown.put(e)
			}
		}
		s = grown
	}
	s.put(&typeEntry[T]{addr: addr, known: known})
	t.slots.Store(s)
}

// put gives e, whose type has none, a slot.
func (s *typeSlots[T]) put(e *typeEntry[T]) {
	i, last := e.addr>>4, uintptr(len(s.entries)-1)
	for s.entries[i&last].Load() != nil {
		i++
	}
	s.entries[i&last].Store(e)
	s.taken++
}

// clear empties t.
func (t *typeTable[T]) clear() {
	t.slots.Store(nil)
}
