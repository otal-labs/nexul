package main

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSignOut_EndsTheConnectCodeASessionMade: whoever holds a laptop that is then signed out may have made a code on it,
// which would sign their phone in after the sign-out.
func TestSignOut_EndsTheConnectCodeASessionMade(t *testing.T) {
	t.Parallel()
	h, store, svc := newRouter(t)
	userID, _ := signedInOwner(t, store, svc)
	exchange := func(code string) int {
		return callAPI(t, h, http.MethodPost, "/api/auth/connect-codes/exchange", "", `{"code":"`+code+`","model":"Pixel 8","os":"Android 15"}`).Code
	}
	for name, signOut := range map[string]func(laptop, phone string) (method, path, by string){
		"signed out from the phone": func(laptop, phone string) (string, string, string) {
			_, held, err := svc.authSvc.AuthenticateSession(t.Context(), laptop, "")
			require.NoError(t, err)
			return http.MethodDelete, "/api/auth/sessions/" + held.ID, phone
		},
		"every other one signed out": func(_, phone string) (string, string, string) {
			return http.MethodDelete, "/api/auth/sessions/others", phone
		},
		"signed out on the laptop": func(laptop, _ string) (string, string, string) {
			return http.MethodDelete, "/api/auth/sessions/current", laptop
		},
	} {
		laptop, err := svc.authSvc.CreateSession(t.Context(), userID)
		require.NoError(t, err)
		phone, err := svc.authSvc.CreateSession(t.Context(), userID)
		require.NoError(t, err)
		mint := func() string {
			rec := callAPI(t, h, http.MethodPost, "/api/auth/connect-codes", laptop, "")
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			return decodeBody[struct {
				Code string `json:"code"`
			}](t, rec).Code
		}
		require.Equal(t, http.StatusOK, exchange(mint()), "%s: the code works before", name)

		code := mint()
		method, path, by := signOut(laptop, phone)
		rec := callAPI(t, h, method, path, by, "")
		require.Less(t, rec.Code, 300, "%s: %s", name, rec.Body.String())
		assert.Equal(t, http.StatusBadRequest, exchange(code), name)
	}
}
