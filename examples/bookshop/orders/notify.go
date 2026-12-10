package orders

import (
	"context"
	"errors"
	"fmt"
	"log"
)

// LogNotifier writes orders to the standard logger.
type LogNotifier struct{}

// Notify logs o.
func (LogNotifier) Notify(ctx context.Context, o Order) error {
	log.Printf("order %s: %d x %s = %s", o.ID, o.Quantity, o.BookID, o.Total)
	return nil
}

// EmailNotifier sends an email per order.
type EmailNotifier struct {
	From string
	Send func(to, subject, body string) error
}

// Notify emails the shop about o.
func (e *EmailNotifier) Notify(ctx context.Context, o Order) error {
	return e.Send(e.From, "New order "+o.ID, fmt.Sprintf("%d x %s", o.Quantity, o.BookID))
}

// MultiNotifier fans out to every notifier and joins their errors.
type MultiNotifier []Notifier

// Notify calls each notifier in turn.
func (m MultiNotifier) Notify(ctx context.Context, o Order) error {
	var errs []error
	for _, n := range m {
		errs = append(errs, n.Notify(ctx, o))
	}
	return errors.Join(errs...)
}
