//go:build tools

// Package tools is excluded by its build tag, so go list never reports it.
// Its files must still be tracked, or the index would look stale forever.
package tools
