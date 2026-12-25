package boundaries_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"slices"
	"strings"
	"testing"
)

const limits = "limits: "

// addressReaders is every function that reads a client's address off a request or a sign-in's device, by "path:Func",
// and what for. One that counts by it names the function that does, which must take httpx.LimitKey; one that calls
// LimitKey itself needs no entry.
var addressReaders = map[string]string{
	"internal/auth/connect.go:Service.ExchangeConnectCode":       limits + "internal/auth/setup.go:failureLimiter.fail",
	"internal/auth/handler.go:Handler.exchangeConnectCode":       limits + "internal/auth/setup.go:failureLimiter.fail",
	"internal/auth/oauth_handler.go:Handler.registerOAuthClient": limits + "internal/auth/setup.go:failureLimiter.fail",
	"internal/auth/handler.go:Handler.redeemOwnerLink":           limits + "internal/auth/setup.go:failureLimiter.fail",
	"internal/auth/passkeys.go:Service.StartPasskeyLogin":        limits + "internal/auth/passkeys.go:passkeyCeremonies.put",
	"internal/auth/passkeys.go:Service.StartPasskeyRegistration": limits + "internal/auth/passkeys.go:passkeyCeremonies.put",
	"internal/auth/setup_handler.go:Handler.unlockSetup":         limits + "internal/auth/setup.go:failureLimiter.blocked",
	"internal/botwebhook/handler.go:ExecuteHandler.execute":      limits + "internal/botwebhook/handler.go:ExecuteHandler.refuse",
	"internal/calendar/booking_handler.go:Handler.book":          limits + "internal/calendar/booking_usecase.go:Service.Book",
	"internal/auth/middleware.go:Service.authenticate":           "records it on the session",
	"internal/auth/model.go:Device":                              "holds it for the session",
	"internal/auth/sessions.go:DeviceFromRequest":                "holds it for the session",
	"internal/auth/sessions.go:Service.CreateSession":            "records it on the session",
	"internal/platform/httpx/httpx.go:ClientAddr":                "is the helper",
	"internal/platform/httpx/proxy.go:ProxyUntrusted":            "tells whether a proxy hides it",
	"internal/platform/httpx/proxy.go:TrustProxies":              "sets it from a trusted proxy's header",
	"internal/platform/httpx/proxy.go:forwardedClient":           "reads it from a trusted proxy's header",
	"internal/platform/live/hub.go:Hub.ServeHTTP":                "logs it",
	"internal/platform/logging/observe.go:observed.finish":       "logs it",
	"internal/platform/publicweb/gate.go:Gate.readBody":          "counts bodies by the wider IPv6 /56 too, beside the key Gate.wrap took",
	"internal/runner/streams.go:Client.stream":                   "logs the runner's own connection to T3 Code",
}

// TestClientAddress_EveryLimitCountsByTheSharedKey: a limit by address counts an IPv6 client by its network, so whatever
// reads the address either counts by httpx.LimitKey or is listed with what it does instead.
func TestClientAddress_EveryLimitCountsByTheSharedKey(t *testing.T) {
	reads, keyed := map[string]bool{}, map[string]bool{}
	eachGuardedGoFile(t, func(rel string, _ *token.FileSet, file *ast.File) {
		for name, decl := range siteDecls(file) {
			key := rel + ":" + name
			reads[key] = reads[key] || readsAddress(decl)
			keyed[key] = keyed[key] || callsLimitKey(decl)
		}
	})
	for _, key := range slices.Sorted(maps.Keys(reads)) {
		if _, listed := addressReaders[key]; reads[key] && !keyed[key] && !listed {
			t.Errorf("%s reads a client's address: count by httpx.LimitKey, or list in addressReaders what it does with it", key)
		}
	}
	for key, why := range addressReaders {
		if !reads[key] || keyed[key] {
			t.Errorf("addressReaders lists %s, which reads no client's address any more or takes LimitKey itself: delete the entry", key)
		}
		if limiter, ok := strings.CutPrefix(why, limits); ok && !keyed[limiter] {
			t.Errorf("%s is limited in %s, which does not count by httpx.LimitKey", key, limiter)
		}
	}
}

func TestClientAddressGuard_FlagsEachWayToReadIt(t *testing.T) {
	for _, tc := range []struct {
		name, src    string
		reads, keyed bool
	}{
		{"the helper", `func f() { _ = httpx.ClientAddr(r) }`, true, false},
		{"the request's field", `func f() { _ = r.RemoteAddr }`, true, false},
		{"a sign-in's device", `func f() { _ = deviceFromCtx(ctx).IP }`, true, false},
		{"a device in a variable", `func f() { d := deviceFromCtx(ctx); _ = d.IP }`, true, false},
		{"a device's name alone", `func f() { _ = deviceFromCtx(ctx).Label }`, false, false},
		{"the shared key", `func f() { _ = httpx.LimitKey(httpx.ClientAddr(r)) }`, true, true},
	} {
		file, err := parser.ParseFile(token.NewFileSet(), "p.go", "package p\n"+tc.src, 0)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if reads, keyed := readsAddress(file), callsLimitKey(file); reads != tc.reads || keyed != tc.keyed {
			t.Errorf("%s: reads %v, keyed %v", tc.name, reads, keyed)
		}
	}
}

// readsAddress reports a use of httpx.ClientAddr, a request's RemoteAddr, or the IP of the device a request came from.
func readsAddress(n ast.Node) bool {
	device := uses(n, "deviceFromCtx") || uses(n, "Device")
	return uses(n, "ClientAddr") || uses(n, "RemoteAddr") || device && uses(n, "IP")
}

func callsLimitKey(n ast.Node) bool { return uses(n, "LimitKey") }

func uses(n ast.Node, name string) bool {
	found := false
	ast.Inspect(n, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		found = found || ok && id.Name == name
		return !found
	})
	return found
}
