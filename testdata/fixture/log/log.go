// Package log shares its import path suffix with the standard library's log
// package, to pin how same-named module and external packages are told apart.
package log

import stdlog "log"

// Println forwards msg to the standard library logger with a prefix.
func Println(msg string) { stdlog.Println("fixture:", msg) }
