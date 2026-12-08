// Package store persists a graph.Graph as a gob snapshot plus meta.json in the
// user cache dir (os.UserCacheDir()/<version.Name>/<sha1 of module root>/), and
// detects when the snapshot is stale relative to the module's files.
//
// Milestone M1 (docs/ROADMAP.md). See docs/DECISIONS.md D-004.
package store
