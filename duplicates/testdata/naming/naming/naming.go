// Package naming holds one sequence in methods and a function literal.
package naming

type Cache struct{}

type Store[T any] struct {
	items []T
}

func (c *Cache) Load() {
	println("n1") // dup:load-start
	println("n2")
	println("n3") // dup:load-end
}

func (s *Store[T]) Fill() {
	println("n1") // dup:fill-start
	println("n2")
	println("n3") // dup:fill-end
}

func (s Store[T]) Peek() {
	println("n1") // dup:peek-start
	println("n2")
	println("n3") // dup:peek-end
}

func Plain() {
	run := func() {
		println("n1") // dup:plain-start
		println("n2")
		println("n3") // dup:plain-end
	}
	run()
}
