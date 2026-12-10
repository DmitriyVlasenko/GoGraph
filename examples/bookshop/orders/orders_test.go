package orders

import (
	"context"
	"errors"
	"testing"

	"example.com/bookshop/catalog"
)

// fakeRepo is a test-only store.Repository.
type fakeRepo struct {
	books map[string]catalog.Book
}

func (f *fakeRepo) Get(ctx context.Context, id string) (catalog.Book, error) {
	b, ok := f.books[id]
	if !ok {
		return catalog.Book{}, catalog.ErrNotFound
	}
	return b, nil
}

func (f *fakeRepo) Save(ctx context.Context, b catalog.Book) error {
	f.books[b.ID] = b
	return nil
}

func (f *fakeRepo) List(ctx context.Context) ([]catalog.Book, error) { return nil, nil }

type recordNotifier struct{ got chan Order }

func (r recordNotifier) Notify(ctx context.Context, o Order) error {
	r.got <- o
	return nil
}

func TestPlaceOrder(t *testing.T) {
	repo := &fakeRepo{books: map[string]catalog.Book{"go": {ID: "go", PriceCents: 4000, Stock: 3}}}
	n := recordNotifier{got: make(chan Order, 1)}
	s := NewService(repo, n)
	o, err := s.PlaceOrder(context.Background(), "go", 2)
	if err != nil {
		t.Fatal(err)
	}
	if o.Total != 8000 || repo.books["go"].Stock != 1 {
		t.Fatalf("order %+v, stock %d", o, repo.books["go"].Stock)
	}
	if got := <-n.got; got.ID != o.ID {
		t.Fatalf("notified %s, want %s", got.ID, o.ID)
	}
	var oos *catalog.OutOfStockError
	if _, err := s.PlaceOrder(context.Background(), "go", 5); !errors.As(err, &oos) {
		t.Fatalf("err = %v, want OutOfStockError", err)
	}
}
