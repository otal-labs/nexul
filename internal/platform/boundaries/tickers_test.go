package boundaries_test

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"testing"
)

// tickers are the loops that wake on a clock, by "path:Func", each with why that is not a poll for work a commit could
// announce (practices/go.md, Concurrency). A reason that starts with a ticket key reads while idle and goes with the fix.
var tickers = map[string]string{
	"ee/auditlog/relay.go:Relay.Run":                                                  "NEXUL-504: fallback beside the commit wake, reads the stream settings and queue every 5 s while idle",
	"ee/license/refresh.go:Service.RunRefreshLoop":                                    "the key runs out by the clock; one settings read every 6 hours",
	"ee/sso/recheck.go:Service.RunRecheckLoop":                                        "external API with no push: the identity provider is asked hourly whether each grant still holds",
	"ee/sso/saml_certificates.go:Service.RunSAMLRefreshLoop":                          "external API with no push: the identity provider publishes metadata by the clock, read hourly",
	"internal/automations/dialin.go:DialinHandler.deliverLoop":                        "fallback beside the commit wake for a failed attempt, every 5 minutes per open dial-in (NEXUL-166)",
	"internal/automations/runs.go:RunCleanupLoop":                                     "retention by the clock: deletes runs past their age hourly",
	"internal/deploy/request_counts.go:Service.RunRequestCounts":                      "NEXUL-506: minutes settle by the clock and Cloudflare has no push, but it reads routes and rules every minute with nothing counted",
	"internal/install/install.go:Host.showElapsed":                                    "the install CLI redraws an elapsed-time line each second; reads nothing",
	"internal/integrations/webhook.go:Relay.Run":                                      "NEXUL-504: fallback beside the commit wake, reads the delivery queue every 5 s while idle",
	"internal/issuesync/sweep.go:Service.RunSweepLoop":                                "external API with no push: GitHub never redelivers a missed webhook, so every 15 minutes it lists changed issues",
	"internal/pairing/shell.go:Service.RunShellUpkeep":                                "retention by the clock: empties command output past its age daily",
	"internal/platform/eventbus/outbox/relay.go:Relay.Run":                            "NEXUL-504: fallback beside the commit wake, reads the outbox every 5 s while idle",
	"internal/runner/client.go:Client.heartbeatLoop":                                  "heartbeat: the runner tells its server it is alive",
	"internal/runner/client.go:Client.logLoop":                                        "the runner sends its in-memory log queue every 2 s; reads no database",
	"internal/runner/client.go:Client.pingLoop":                                       "heartbeat: a ping finds a half-open socket nothing else would time out",
	"internal/runner/executor.go:ShellExecutor.awaitUpgradeReport":                    "waits, bounded, for a file a detached upgrade writes on the runner's host; nothing announces it",
	"internal/runner/handler.go:Handler.watchdog":                                     "heartbeat: drops a runner that missed its beats; reads memory only",
	"internal/runner/hostmetrics.go:Client.watchMetrics":                              "a per-minute time series of the runner's host, sampled by the clock",
	"internal/runner/requestcounts.go:Client.watchRequests":                           "external API with no push: the runner reads Traefik's metrics page on its own host",
	"internal/runner/secretcheck.go:SecretCheck.run":                                  "external API with no push: secret managers are asked whether a deployed value changed",
	"internal/runner/swap.go:ShellExecutor.waitHealthy":                               "waits, bounded, for Docker to report a container healthy; Docker has no push for it here",
	"internal/runner/t3code.go:Client.factsLoop":                                      "the runner restates its computer's facts every 6 hours beside the on-change report",
	"internal/runner/t3code.go:t3Keeper.run":                                          "the runner probes its local T3 Code, which has no push, to restart it when it dies",
	"internal/t3rpc/conn.go:Conn.keepalive":                                           "heartbeat: a ping finds a socket a tunnel cut without a close frame",
	"internal/voice/poller.go:Service.RunReconciliation":                              "NEXUL-505: LiveKit has no push on localhost, but it reads the connector every 30 s with nobody in voice",
	"internal/workspace/destination_relay.go:NotificationService.RunDestinationRelay": "NEXUL-504: fallback beside the commit wake, reads the destination queue every 5 s while idle",
}

// TestTickers_EveryOneIsListedWithWhyItIsNotAPoll: a loop that wakes on a clock reads while nothing happens and adds its
// interval to every delivery, so a new one either waits on the commit broadcast or says here why it cannot.
func TestTickers_EveryOneIsListedWithWhyItIsNotAPoll(t *testing.T) {
	found := map[string]string{}
	eachGuardedGoFile(t, func(rel string, fset *token.FileSet, file *ast.File) {
		for key, at := range tickerSites(fset, file, rel) {
			found[key] = cmp.Or(found[key], at)
		}
	})
	var unlisted, stale []string
	for key, at := range found {
		if _, ok := tickers[key]; !ok {
			unlisted = append(unlisted, key+" ("+at+")")
		}
	}
	for key := range tickers {
		if _, ok := found[key]; !ok {
			stale = append(stale, key)
		}
	}
	slices.Sort(unlisted)
	slices.Sort(stale)
	if len(unlisted) > 0 {
		t.Errorf("these wake on a clock: wait on the storage serializer's commit broadcast (store.CommitsTo, practices/go.md Concurrency) instead, or list each in tickers with why it is not a poll (an external API with no push, a heartbeat, work due by the clock); one that reads the database every tick while idle is a ticket:\n%s", strings.Join(unlisted, "\n"))
	}
	if len(stale) > 0 {
		t.Errorf("tickers lists what starts no ticker any more: delete these entries:\n%s", strings.Join(stale, "\n"))
	}
}

// TestTickerGuard_FlagsEachClock runs the guard over source it must flag and source it must let through.
func TestTickerGuard_FlagsEachClock(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		flag      bool
	}{
		{"a ticker", `func f() { _ = time.NewTicker(time.Second) }`, true},
		{"a tick channel", `func f() { for range time.Tick(time.Second) {} }`, true},
		{"a ticker in a method", `func (r *R) Run() { t := time.NewTicker(r.every); defer t.Stop() }`, true},
		{"a ticker in a package var", `var t = time.NewTicker(time.Minute)`, true},
		{"a one-shot timer", `func f() { _ = time.NewTimer(time.Second) }`, false},
		{"a commit wake", `func f(wake func() <-chan struct{}) { <-wake() }`, false},
	} {
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, "p.go", "package p\n"+tc.src, 0)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got := len(tickerSites(fset, file, "p.go")) > 0; got != tc.flag {
			t.Errorf("%s: flagged %v, want %v", tc.name, got, tc.flag)
		}
	}
}

// tickerSites finds every time.NewTicker and time.Tick call, keyed by the declaration it is in.
func tickerSites(fset *token.FileSet, file *ast.File, rel string) map[string]string {
	sites := map[string]string{}
	for name, decl := range siteDecls(file) {
		ast.Inspect(decl, func(n ast.Node) bool {
			if c, ok := n.(*ast.CallExpr); ok && (named(c.Fun, "time", "NewTicker") || named(c.Fun, "time", "Tick")) {
				sites[rel+":"+name] = fmt.Sprintf("line %d", fset.Position(c.Pos()).Line)
			}
			return true
		})
	}
	return sites
}
