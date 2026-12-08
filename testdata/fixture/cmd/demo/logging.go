package main

import (
	"log"

	flog "example.com/fixture/log"
)

// logBoth is never called (dead code). It calls two different Println funcs.
func logBoth() {
	log.Println("std")
	flog.Println("module")
}
