package plays

import (
	"fmt"

	"github.com/otal-labs/nexul/internal/platform/ids"
)

// fenceMarkers are a fresh pair of markers for one piece of untrusted text: their nonce is unknown to whoever wrote the
// text, so nothing inside can print the closing one, nested or not.
func fenceMarkers(kind string) (begin, end string) {
	nonce := ids.New()
	return fmt.Sprintf("----- BEGIN %s %s -----", kind, nonce), fmt.Sprintf("----- END %s %s -----", kind, nonce)
}
