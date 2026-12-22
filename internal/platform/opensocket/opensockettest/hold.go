// Package opensockettest holds a test's sockets the way RequireWS holds a signed-in person's.
package opensockettest

import (
	"net/http"

	"github.com/otal-labs/nexul/internal/platform/opensocket"
)

// Hold serves next with every request held as an open socket that nothing ever ends.
func Hold(next http.Handler) http.Handler { return HoldIn(&opensocket.Registry{}, next) }

// HoldIn is Hold with the sockets in reg.
func HoldIn(reg *opensocket.Registry, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, release := reg.Hold(r.Context(), r.URL.Query().Get("credential"))
		defer release()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
