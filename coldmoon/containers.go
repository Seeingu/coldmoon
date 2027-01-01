package coldmoon

import "reflect"

func funcEqual[F any](a, b F) bool {
	return reflect.ValueOf(a).Pointer() == reflect.ValueOf(b).Pointer()
}

type stack[T any] struct {
	data []T
}

func newStack[T any]() *stack[T] {
	return &stack[T]{}
}

func (s *stack[T]) Data() []T {
	return s.data
}

func (s *stack[T]) Push(v T) {
	s.data = append(s.data, v)
}

func (s *stack[T]) Pop() T {
	if len(s.data) == 0 {
		panic("stack is empty")
	}
	v := s.data[len(s.data)-1]
	s.data = s.data[:len(s.data)-1]
	return v
}

func (s *stack[T]) Peek() T {
	return s.data[len(s.data)-1]
}

func (s *stack[T]) IsEmpty() bool {
	return len(s.data) == 0
}

func (s *stack[T]) Len() int {
	return len(s.data)
}

func (s *stack[T]) Index(i int) T {
	return s.data[i]
}

func (s *stack[T]) Clear() {
	s.data = []T{}
}

type queue[T any] struct {
	items []T
}

func (q *queue[T]) Data() []T {
	return q.items
}

func (q *queue[T]) Enqueue(item T) {
	q.items = append(q.items, item)
}

func (q *queue[T]) Dequeue() T {
	if len(q.items) == 0 {
		panic("queue is empty")
	}
	item := q.items[0]
	q.items = q.items[1:]
	return item
}

func (q *queue[T]) IsEmpty() bool {
	return len(q.items) == 0
}
