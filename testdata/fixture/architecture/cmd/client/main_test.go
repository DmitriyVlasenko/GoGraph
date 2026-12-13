package main

import "net/http"

type fake struct{}

func (fake) ServeHTTP(http.ResponseWriter, *http.Request) {}

func init() { http.Handle("GET /test-only", fake{}) }
