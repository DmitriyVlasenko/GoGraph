// Package viz serves the 3D graph viewer: a localhost HTTP server with a JSON
// API over the live graph (views, node cards, search), the agent lens as
// Server-Sent Events (/api/events, when an MCP server runs in the same
// process), and an embedded (go:embed) front end. No build step, no CDN.
//
// Node IDs in the API are identity QNames, stable across reindexes. Every
// view is capped (maxNodes) and reports what it left out. Requests with a
// Host header other than the loopback listener's are refused.
package viz
