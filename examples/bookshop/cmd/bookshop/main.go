// Command bookshop runs the shop's HTTP API.
package main

import (
	"log"
	"net/http"

	"example.com/bookshop/catalog"
	"example.com/bookshop/httpapi"
	"example.com/bookshop/orders"
	"example.com/bookshop/store/cached"
	"example.com/bookshop/store/memory"
)

func main() {
	repo := cached.Wrap(memory.New(
		catalog.Book{ID: "gopl", Title: "The Go Programming Language", Author: "Donovan, Kernighan", PriceCents: 4499, Stock: 10},
		catalog.Book{ID: "lgwt", Title: "Learn Go with Tests", Author: "James", PriceCents: 0, Stock: 100},
	), 128)
	notify := orders.MultiNotifier{orders.LogNotifier{}, &orders.EmailNotifier{From: "shop@example.com", Send: sendMail}}
	api := httpapi.NewServer(repo, orders.NewService(repo, notify))
	log.Fatal(http.ListenAndServe("127.0.0.1:8080", httpapi.Logging(api)))
}

func sendMail(to, subject, body string) error {
	log.Printf("mail to %s: %s", to, subject)
	return nil
}
