package main

import (
	"net/http"
	"strings"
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

// TestSignOut_OfOneDevice_LeavesWhatItDidNotMake: a code on the desk's screen outlives the phone's sign-out, and an Owner's
// link, kept in the same table, was made on no device. Signing out everywhere else still ends both.
func TestSignOut_OfOneDevice_LeavesWhatItDidNotMake(t *testing.T) {
	t.Parallel()
	h, store, svc := newRouter(t)
	userID, _ := signedInOwner(t, store, svc)
	session := func() string {
		token, err := svc.authSvc.CreateSession(t.Context(), userID)
		require.NoError(t, err)
		return token
	}
	makers := map[string]struct {
		mint func(desk string) string
		use  func(minted string) int
	}{
		"another device's code": {
			func(desk string) string {
				rec := callAPI(t, h, http.MethodPost, "/api/auth/connect-codes", desk, "")
				require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
				return decodeBody[struct {
					Code string `json:"code"`
				}](t, rec).Code
			},
			func(code string) int {
				return callAPI(t, h, http.MethodPost, "/api/auth/connect-codes/exchange", "", `{"code":"`+code+`"}`).Code
			},
		},
		"an Owner's link": {
			func(string) string {
				link, err := svc.authSvc.MintOwnerLink(t.Context(), "")
				require.NoError(t, err)
				return link.Path[strings.Index(link.Path, "#")+1:]
			},
			func(token string) int {
				return callAPI(t, h, http.MethodPost, "/api/auth/owner-links/redeem", "", `{"token":"`+token+`"}`).Code
			},
		},
	}
	for name, m := range makers {
		desk, other := session(), session()
		minted := m.mint(desk)
		require.Less(t, callAPI(t, h, http.MethodDelete, "/api/auth/sessions/current", other, "").Code, 300)
		assert.Equal(t, http.StatusOK, m.use(minted), "%s: after another device signed out", name)

		minted = m.mint(desk)
		require.Less(t, callAPI(t, h, http.MethodDelete, "/api/auth/sessions/others", desk, "").Code, 300)
		assert.Equal(t, http.StatusBadRequest, m.use(minted), "%s: after signing out everywhere else", name)
	}
}
