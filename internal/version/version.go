// Package version holds the tool's name and build version. The go.mod
// module path and cmd/gograph carry the name too.
package version

import "runtime/debug"

// Name is the binary and product name.
const Name = "gograph"

// Version is set by release builds:
//
//	go build -ldflags "-X github.com/DmitriyVlasenko/GoGraph/internal/version.Version=v0.1.0" ./cmd/gograph
//
// Other builds take the module version the go command recorded, so
// "go install ...@v0.1.0" reports v0.1.0. Without one it stays "dev".
var Version = "dev"

func init() {
	if info, ok := debug.ReadBuildInfo(); ok {
		Version = resolve(Version, info.Main.Version)
	}
}

// resolve prefers the version set by the linker over the module version.
func resolve(linked, module string) string {
	if linked != "dev" || module == "" || module == "(devel)" {
		return linked
	}
	return module
}

// String returns "name version", for example "gograph v0.1.0".
func String() string { return Name + " " + Version }
