// Package version holds the tool's name and build version. The go.mod
// module path and cmd/gograph carry the name too.
package version

// Name is the binary and product name.
const Name = "gograph"

// Version is overridden at release time:
//
//	go build -ldflags "-X github.com/DmitriyVlasenko/GoGraph/internal/version.Version=v0.1.0" ./cmd/gograph
var Version = "dev"

// String returns "name version", for example "gograph dev".
func String() string { return Name + " " + Version }
