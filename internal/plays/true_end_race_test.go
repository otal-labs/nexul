//go:build race

package plays

// The race detector makes a story cost ten times as much; a plain build, which the merge gate and the nightly run, tells them all.
func init() { tellOneIn = 4 }
