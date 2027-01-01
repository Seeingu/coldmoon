package coldmoon

// maxFastShapeSlots caps the number of properties kept in contiguous fast
// shape-indexed storage before an object transparently migrates to dictionary
// mode.
const maxFastShapeSlots = 64

// Shape represents a hidden-class transition node describing the exact ordered
// slot layout of ordinary objects sharing the same non-index string property
// insertion history.
type Shape struct {
	ID          uint32
	Parent      *Shape
	Key         string
	SlotIndex   int
	SlotCount   int
	Transitions map[string]*Shape
	Keys        []string
	keyIndex    map[string]int
}

// SlotOf returns the contiguous slot index of key in this Shape.
func (s *Shape) SlotOf(key string) (int, bool) {
	if s == nil || s.keyIndex == nil {
		return 0, false
	}
	idx, ok := s.keyIndex[key]
	return idx, ok
}

// ShapeTable owns the per-Agent hidden-class transition tree.
type ShapeTable struct {
	root   *Shape
	nextID uint32
}

// NewShapeTable creates a fresh per-Agent ShapeTable with root Shape ID 1.
func NewShapeTable() *ShapeTable {
	return &ShapeTable{
		root: &Shape{
			ID:        1,
			SlotIndex: -1,
			SlotCount: 0,
		},
		nextID: 2,
	}
}

// Root returns the empty root Shape shared by newly created ordinary objects.
func (st *ShapeTable) Root() *Shape {
	return st.root
}

// Transition returns the child Shape obtained by appending key to parent.
func (st *ShapeTable) Transition(parent *Shape, key string) *Shape {
	if parent.Transitions != nil {
		if child, ok := parent.Transitions[key]; ok {
			return child
		}
	}
	keys := make([]string, len(parent.Keys)+1)
	copy(keys, parent.Keys)
	keys[len(parent.Keys)] = key

	keyIndex := make(map[string]int, len(keys))
	for i, k := range keys {
		keyIndex[k] = i
	}

	child := &Shape{
		ID:        st.nextID,
		Parent:    parent,
		Key:       key,
		SlotIndex: parent.SlotCount,
		SlotCount: parent.SlotCount + 1,
		Keys:      keys,
		keyIndex:  keyIndex,
	}
	st.nextID++
	if parent.Transitions == nil {
		parent.Transitions = make(map[string]*Shape, 4)
	}
	parent.Transitions[key] = child
	return child
}
