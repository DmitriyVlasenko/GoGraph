// Package version holds the tool's name and build version.
//
// Name is one of the three places the working name lives (see CLAUDE.md).
package version

// Name is the binary and product name. It is a working name until the final one is chosen.
const Name = "gograph"

// Version is overridden at release time:
//
//	go build -ldflags "-X gograph/internal/version.Version=v0.1.0" ./cmd/gograph
var Version = "dev"

// String returns "name version", for example "gograph dev".
func String() string { return Name + " " + Version }
