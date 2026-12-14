// Command gograph indexes a Go module into a code graph and serves it to AI
// agents over MCP and to humans as a 3D view.
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/DmitriyVlasenko/GoGraph/internal/version"
)

const usage = `%[1]s: a compiler-accurate code graph of a Go module, for AI agents and humans.

Usage:
  %[1]s index [--index-dir D] [dir]
                      build the graph of the module containing dir (default .)
  %[1]s mcp [--viz 127.0.0.1:7780] [--index-dir D] [dir]
                      serve the graph as MCP tools over stdio; reindexes when files change;
                      --viz also serves the 3D viewer, lighting up what the agent asks about
  %[1]s call [-C dir] [--index-dir D] <tool> ['{"arg": value}']
                      run one MCP tool and print its answer, e.g. call trace '{"name":"Total"}'
  %[1]s serve [--addr 127.0.0.1:7777] [--index-dir D] [dir]
                      serve the 3D graph viewer on a loopback address
  %[1]s diagram [--view overview|flow|services|detailed] [--route R] [--service S]
                [--focus F] [--possible] [--raw] [--index-dir D] [dir]
                      print an Architecture view as a Mermaid diagram in Markdown
  %[1]s install [--force] [dir]
                      add the MCP server for the module at dir to ./.mcp.json (Claude Code)
                      and print the setup for other clients
  %[1]s version       print the version
`

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

// run executes the CLI and returns the process exit code. It never writes to
// stdout in mcp mode except through the MCP transport.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintf(stderr, usage, version.Name)
		return 2
	}
	switch cmd := args[0]; cmd {
	case "version", "-v", "--version":
		fmt.Fprintln(stdout, version.String())
		return 0
	case "help", "-h", "--help":
		fmt.Fprintf(stdout, usage, version.Name)
		return 0
	case "index":
		return cmdIndex(args[1:], stdout, stderr)
	case "mcp":
		return cmdMCP(args[1:], stderr)
	case "call":
		return cmdCall(args[1:], stdout, stderr)
	case "serve":
		return cmdServe(args[1:], stdout, stderr)
	case "diagram":
		return cmdDiagram(args[1:], stdout, stderr)
	case "install":
		return cmdInstall(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "%s: unknown command %q\n\n", version.Name, cmd)
		fmt.Fprintf(stderr, usage, version.Name)
		return 2
	}
}
