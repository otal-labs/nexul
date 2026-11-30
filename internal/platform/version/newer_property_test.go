package version

import (
	"fmt"
	"math/rand/v2"
	"testing"
)

// TestNewer_OrdersBetasByTheirNumberNotTheirSpelling holds update checks to one order: v0.3.9-beta is older than
// v0.3.10-beta, nothing is newer than itself, and two releases are never each newer than the other.
func TestNewer_OrdersBetasByTheirNumberNotTheirSpelling(t *testing.T) {
	rng := rand.New(rand.NewPCG(4, 8))
	tag := func(n int) string { return fmt.Sprintf("v0.3.%d-beta", n) }
	for range 500 {
		a, b := rng.IntN(400), rng.IntN(400)
		if Newer(tag(a), tag(a)) {
			t.Fatalf("%s is newer than itself", tag(a))
		}
		if got := Newer(tag(a), tag(b)); got != (a > b) {
			t.Fatalf("Newer(%s, %s) = %v", tag(a), tag(b), got)
		}
		if Newer(tag(a), tag(b)) && Newer(tag(b), tag(a)) {
			t.Fatalf("%s and %s are each newer than the other", tag(a), tag(b))
		}
	}
	for _, unreadable := range []string{"dev", "", "main", "0.3.4"} {
		if !Newer("v0.3.4-beta", unreadable) || Newer(unreadable, unreadable) {
			t.Fatalf("a tag semver cannot read (%q) must count as differing, and never newer than itself", unreadable)
		}
	}
}
