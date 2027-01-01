package coldmoon

import (
	"math"
	"sort"
	"strconv"
)

// PropertyStorage stores an object's own properties in either:
//   - Fast Shape Mode (shape != nil): contiguous []PropertyDescriptor slice
//     indexed by a per-Agent Shape hidden class (0 Go map allocations), used
//     for ordinary non-index string properties up to maxFastShapeSlots.
//   - Dictionary Mode (shape == nil): insertion-ordered map fallback used on
//     Delete, Symbol keys, integer/array-index keys, or >maxFastShapeSlots.
type PropertyStorage struct {
	shape      *Shape
	shapes     *ShapeTable
	slots      []PropertyDescriptor
	properties map[PropertyKey]*PropertyDescriptor
	order      []PropertyKey
}

func NewPropertyStorage() PropertyStorage {
	return PropertyStorage{
		properties: make(map[PropertyKey]*PropertyDescriptor),
	}
}

func NewPropertyStorageWithShapes(shapes *ShapeTable) PropertyStorage {
	if shapes == nil {
		return NewPropertyStorage()
	}
	return PropertyStorage{
		shape:  shapes.Root(),
		shapes: shapes,
	}
}

func (ps *PropertyStorage) ShapeID() uint32 {
	if ps.shape == nil {
		return 0
	}
	return ps.shape.ID
}

func (ps *PropertyStorage) toDictionary() {
	if ps.shape == nil {
		if ps.properties == nil {
			ps.properties = make(map[PropertyKey]*PropertyDescriptor)
		}
		return
	}
	props := make(map[PropertyKey]*PropertyDescriptor, len(ps.slots))
	order := make([]PropertyKey, len(ps.slots))
	for i, k := range ps.shape.Keys {
		pk := NewStringPropertyKey(k)
		desc := ps.slots[i]
		props[pk] = &desc
		order[i] = pk
	}
	ps.properties = props
	ps.order = order
	ps.shape = nil
	ps.slots = nil
}

func isArrayIndexString(s string) bool {
	if len(s) == 0 || len(s) > 10 {
		return false
	}
	c0 := s[0]
	if c0 < '0' || c0 > '9' {
		return false
	}
	if c0 == '0' {
		return len(s) == 1
	}
	for i := 1; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	index, err := strconv.ParseUint(s, 10, 32)
	return err == nil && index < math.MaxUint32
}

func (ps *PropertyStorage) Get(key PropertyKey) *PropertyDescriptor {
	if ps.shape != nil {
		sk, ok := key.(StringPropertyKey)
		if !ok {
			return nil
		}
		idx, exists := ps.shape.SlotOf(sk.Value)
		if !exists {
			return nil
		}
		return &ps.slots[idx]
	}
	return ps.properties[key]
}

func (ps *PropertyStorage) Set(key PropertyKey, value *PropertyDescriptor) {
	if ps.shape != nil {
		if sk, ok := key.(StringPropertyKey); ok && !isArrayIndexString(sk.Value) {
			if idx, exists := ps.shape.SlotOf(sk.Value); exists {
				ps.slots[idx] = *value
				return
			}
			if ps.shape.SlotCount < maxFastShapeSlots && ps.shapes != nil {
				ps.shape = ps.shapes.Transition(ps.shape, sk.Value)
				ps.slots = append(ps.slots, *value)
				return
			}
		}
		ps.toDictionary()
	}
	if ps.properties == nil {
		ps.properties = make(map[PropertyKey]*PropertyDescriptor)
	}
	if _, exists := ps.properties[key]; !exists {
		ps.order = append(ps.order, key)
	}
	ps.properties[key] = value
}

func (ps *PropertyStorage) Delete(key PropertyKey) {
	if ps.shape != nil {
		sk, ok := key.(StringPropertyKey)
		if !ok {
			return
		}
		if _, exists := ps.shape.SlotOf(sk.Value); !exists {
			return
		}
		ps.toDictionary()
	}
	if _, exists := ps.properties[key]; !exists {
		return
	}
	delete(ps.properties, key)
	for index, existing := range ps.order {
		if existing == key {
			ps.order = append(ps.order[:index], ps.order[index+1:]...)
			return
		}
	}
}

func (ps *PropertyStorage) Has(key PropertyKey) bool {
	if ps.shape != nil {
		sk, ok := key.(StringPropertyKey)
		if !ok {
			return false
		}
		_, exists := ps.shape.SlotOf(sk.Value)
		return exists
	}
	_, ok := ps.properties[key]
	return ok
}

func (ps *PropertyStorage) Len() int {
	if ps.shape != nil {
		return len(ps.slots)
	}
	return len(ps.properties)
}

func (ps *PropertyStorage) Descriptors() []*PropertyDescriptor {
	if ps.shape != nil {
		descriptors := make([]*PropertyDescriptor, len(ps.slots))
		for i := range ps.slots {
			descriptors[i] = &ps.slots[i]
		}
		return descriptors
	}
	descriptors := make([]*PropertyDescriptor, 0, len(ps.order))
	for _, key := range ps.order {
		if descriptor, ok := ps.properties[key]; ok {
			descriptors = append(descriptors, descriptor)
		}
	}
	return descriptors
}

// OrderedKeys implements the OrdinaryOwnPropertyKeys ordering contract:
// integer indices ascending, then strings by insertion, then Symbols by
// insertion.
func (ps *PropertyStorage) OrderedKeys() []PropertyKey {
	if ps.shape != nil {
		keys := make([]PropertyKey, len(ps.shape.Keys))
		for i, k := range ps.shape.Keys {
			keys[i] = NewStringPropertyKey(k)
		}
		return keys
	}
	var indices []PropertyKey
	var stringsInOrder []PropertyKey
	var symbolsInOrder []PropertyKey
	for _, key := range ps.order {
		if _, exists := ps.properties[key]; !exists {
			continue
		}
		if _, isIndex := propertyKeyArrayIndex(key); isIndex {
			indices = append(indices, key)
			continue
		}
		switch key.(type) {
		case StringPropertyKey:
			stringsInOrder = append(stringsInOrder, key)
		case SymbolPropertyKey:
			symbolsInOrder = append(symbolsInOrder, key)
		default:
			stringsInOrder = append(stringsInOrder, key)
		}
	}
	sort.SliceStable(indices, func(left, right int) bool {
		leftIndex, _ := propertyKeyArrayIndex(indices[left])
		rightIndex, _ := propertyKeyArrayIndex(indices[right])
		return leftIndex < rightIndex
	})

	keys := make([]PropertyKey, 0, len(ps.properties))
	keys = append(keys, indices...)
	keys = append(keys, stringsInOrder...)
	keys = append(keys, symbolsInOrder...)
	return keys
}

func propertyKeyArrayIndex(key PropertyKey) (uint32, bool) {
	switch value := key.(type) {
	case IntegerIndexPropertyKey:
		if value.Value < 0 || uint64(value.Value) >= math.MaxUint32 {
			return 0, false
		}
		return uint32(value.Value), true
	case StringPropertyKey:
		index, err := strconv.ParseUint(value.Value, 10, 32)
		if err != nil || index >= math.MaxUint32 || strconv.FormatUint(index, 10) != value.Value {
			return 0, false
		}
		return uint32(index), true
	default:
		return 0, false
	}
}
