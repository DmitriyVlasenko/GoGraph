package main

import "example.com/fixture/shapes"

// useGenerics instantiates generic code from another package.
func useGenerics() int {
	var l shapes.List[int]
	l.Push(1)
	labels := shapes.Map[int, string]([]int{1}, func(int) string { return "" })
	return l.Len() + len(labels)
}
