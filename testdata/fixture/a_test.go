package fixture

// This init sorts before fixture.go by file name, but production inits are
// numbered first, so their names never depend on test files.
func init() { registered = append(registered, Default) }
