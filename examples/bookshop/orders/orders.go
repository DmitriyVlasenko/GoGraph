// Package orders places orders against the catalog and notifies customers.
package orders

import (
	"context"
	"fmt"
	"log"
	"time"

	"example.com/bookshop/catalog"
	"example.com/bookshop/store"
)

// Order is a placed order.
type Order struct {
	ID       string
	BookID   string
	Quantity int
	Total    catalog.Money
	PlacedAt time.Time
}

// Notifier tells someone about a placed order.
type Notifier interface {
	Notify(ctx context.Context, o Order) error
}

// Service places orders.
type Service struct {
	repo   store.Repository
	notify Notifier
	seq    int
}

// NewService returns a Service using repo for stock and n for notifications.
func NewService(repo store.Repository, n Notifier) *Service {
	return &Service{repo: repo, notify: n}
}

// PlaceOrder reserves qty copies of a book and notifies asynchronously.
func (s *Service) PlaceOrder(ctx context.Context, bookID string, qty int) (Order, error) {
	if qty <= 0 {
		return Order{}, fmt.Errorf("quantity must be positive, got %d", qty)
	}
	b, err := s.repo.Get(ctx, bookID)
	if err != nil {
		return Order{}, fmt.Errorf("place order: %w", err)
	}
	if b.Stock < qty {
		return Order{}, &catalog.OutOfStockError{BookID: bookID, Requested: qty, Left: b.Stock}
	}
	b.Stock -= qty
	if err := s.repo.Save(ctx, b); err != nil {
		return Order{}, fmt.Errorf("place order: %w", err)
	}
	s.seq++
	o := Order{
		ID:       fmt.Sprintf("o-%d", s.seq),
		BookID:   bookID,
		Quantity: qty,
		Total:    b.Price() * catalog.Money(qty),
		PlacedAt: time.Now(),
	}
	go s.notifyAsync(o)
	return o, nil
}

func (s *Service) notifyAsync(o Order) {
	if err := s.notify.Notify(context.Background(), o); err != nil {
		log.Printf("notify order %s: %v", o.ID, err)
	}
}
