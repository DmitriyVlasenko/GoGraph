package index

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"testing"
)

const genericsSrc = `package p

type Getter[T any] interface{ Get() T }
type IntGetter interface{ Get() int }
type SliceGetter interface{ Get() []int }
type Cell[T any] interface{ Getter[T]; Set(T) }
type Same[T any] interface{ Key() T; Val() T }
type Two[A interface{ M() }, B any] interface{ Key() A; Val() B }
type Keyed[K comparable] interface{ Key() K }
type Nexter[T any] interface{ Next() T }
type Phantom[T any] interface{ Get() int }
type Number interface{ ~int | ~float64 }
type Text interface{ ~string | ~int }
type NumGetter[N Number] interface{ Get() N }
type StringGetter interface{ Get() string }
type Both interface{ Slice() []int; Elem() int }
type Mapper[K comparable, V any] interface{ Map(map[K]V, ...func(K) V) chan *V }
type Orderer[T interface{ Less(T) bool }] interface{ Min() T }

type Int struct{}
func (Int) Get() int { return 0 }
type Str struct{}
func (Str) Get() string { return "" }
type Mixed struct{}
func (Mixed) Get() int { return 0 }
func (Mixed) Set(string) {}
type FuncKey struct{}
func (FuncKey) Key() func() { return nil }

type Box[T any] struct{ v T }
func (b Box[T]) Get() T { return b.v }
func (b *Box[T]) Set(T) {}
type IntsOf[T any] struct{}
func (IntsOf[T]) Get() []T { return nil }
type Pair[K, V any] struct{}
func (Pair[K, V]) Key() (k K) { return }
func (Pair[K, V]) Val() (v V) { return }
type Dup[T any] struct{}
func (Dup[T]) Key() (t T) { return }
func (Dup[T]) Val() (t T) { return }
type Twice[T any] struct{}
func (Twice[T]) Key() (t T) { return }
func (Twice[T]) Val() (t []T) { return }
type Loop[T any] struct{}
func (l *Loop[T]) Next() *Loop[T] { return l }
type TextBox[T Text] struct{}
func (TextBox[T]) Get() (t T) { return }
type Slices[S ~[]E, E any] struct{}
func (Slices[S, E]) Get() (s S) { return }
type Ptr[T any, P interface{ *T; Init() }] struct{}
func (Ptr[T, P]) Get() (p P) { return }
type Conf struct{}
func (*Conf) Init() {}
type ConfGetter interface{ Get() *Conf }
type Split[T any] struct{}
func (Split[T]) Slice() []T { return nil }
func (Split[T]) Elem() (t T) { return }
type M[A comparable, B any] struct{}
func (M[A, B]) Map(map[A]B, ...func(A) B) chan *B { return nil }
type M2 struct{}
func (M2) Map(map[string]int, ...func(string) bool) chan *int { return nil }
type Ord struct{}
func (Ord) Less(Ord) bool { return false }
func (Ord) Min() Ord { return Ord{} }
type NoOrd struct{}
func (NoOrd) Min() int { return 0 }
type Embeds struct{ Box[int] }
`

func TestImplementsGeneric(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", genericsSrc, 0)
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := new(types.Config).Check("p", fset, []*ast.File{f}, nil)
	if err != nil {
		t.Fatal(err)
	}
	named := func(name string) *types.Named { return pkg.Scope().Lookup(name).Type().(*types.Named) }
	for _, c := range []struct {
		typ, iface string
		want       match
		pointer    bool
	}{
		{"Int", "Getter", matchAll, false},
		{"Int", "Phantom", matchAll, false}, // T appears in no method
		{"Str", "Phantom", matchNone, false},
		{"Int", "NumGetter", matchAll, false},
		{"Str", "NumGetter", matchNone, false}, // string is not a Number
		{"FuncKey", "Keyed", matchNone, false}, // func() is not comparable
		{"Mixed", "Getter", matchAll, false},
		{"Mixed", "Cell", matchNone, false}, // T = int and T = string
		{"Embeds", "Cell", matchAll, true},  // promoted from Box[int]
		{"Embeds", "IntGetter", matchAll, false},

		{"Box", "Getter", matchAll, false},
		{"Box", "Cell", matchAll, true},
		{"Box", "IntGetter", matchSome, false},
		{"Box", "SliceGetter", matchSome, false},
		{"Box", "NumGetter", matchSome, false}, // only for a Number
		{"Box", "Keyed", matchNone, false},     // no method Key
		{"IntsOf", "Getter", matchAll, false},
		{"IntsOf", "SliceGetter", matchSome, false},
		{"IntsOf", "IntGetter", matchNone, false}, // []T is never int
		{"Pair", "Keyed", matchSome, false},       // only for a comparable K
		{"Pair", "Same", matchSome, false},        // only when K = V
		{"Twice", "Same", matchNone, false},       // T = []T has no solution
		{"Dup", "Same", matchAll, false},
		{"Dup", "Two", matchSome, false}, // only for a T with M
		{"Loop", "Nexter", matchAll, true},
		{"TextBox", "NumGetter", matchSome, false}, // int fits both constraints
		{"TextBox", "IntGetter", matchSome, false},
		{"TextBox", "SliceGetter", matchNone, false},
		{"Slices", "SliceGetter", matchSome, false}, // E follows from S
		{"Ptr", "ConfGetter", matchSome, false},     // T follows from P
		{"Split", "Both", matchSome, false},
		{"M", "Mapper", matchAll, false},
		{"M2", "Mapper", matchNone, false}, // V = int and V = bool
		{"Ord", "Orderer", matchAll, false},
		{"NoOrd", "Orderer", matchNone, false}, // int has no Less
	} {
		if m, ptr := implementsGeneric(named(c.typ), named(c.iface)); m != c.want || ptr != c.pointer {
			t.Errorf("%s implements %s: match %d pointer %v, want %d %v", c.typ, c.iface, m, ptr, c.want, c.pointer)
		}
	}
}
