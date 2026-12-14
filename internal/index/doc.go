// Package index loads a Go module with go/packages and go/types and extracts
// it into a graph.Graph. It is the only package allowed to import go/types,
// go/packages or SSA.
//
// It extracts nodes; contains, imports, embeds, static calls, references and
// implements edges; external stub nodes; and dynamic call edges from SSA +
// VTA (FlagDynamic).
package index
