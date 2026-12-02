//go:build !unix

package tools

// openNoFollow is nothing where the platform has no flag for it (Windows):
// the open is a plain one, and the judgement of the resolved path is all
// that stands between the resolve and the open.
const openNoFollow = 0
