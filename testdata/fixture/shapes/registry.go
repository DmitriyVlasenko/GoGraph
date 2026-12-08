package shapes

import "sync"

// Registry embeds sync.Mutex, so Lock and Unlock are promoted methods.
type Registry struct {
	sync.Mutex
	items []Shape
}

// Add stores s. Unlock is called in a defer statement.
func (r *Registry) Add(s Shape) {
	r.Lock()
	defer r.Unlock()
	r.items = append(r.items, s)
}

// Areas computes areas concurrently: a go statement and a channel.
func (r *Registry) Areas() []float64 {
	r.Lock()
	defer r.Unlock()
	out := make(chan float64, len(r.items))
	for _, s := range r.items {
		go worker(s, out)
	}
	res := make([]float64, 0, len(r.items))
	for range r.items {
		res = append(res, <-out)
	}
	return res
}

// worker is unexported and only ever started with go.
func worker(s Shape, out chan<- float64) { out <- s.Area() }

// Map is generic; the call through f is a dynamic call to a func value.
func Map[T, U any](xs []T, f func(T) U) []U {
	ys := make([]U, 0, len(xs))
	for _, x := range xs {
		ys = append(ys, f(x))
	}
	return ys
}
