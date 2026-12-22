package deploy

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// The bounds of a preview's sign-in (ADR 0422).
const (
	// passTTL is how long the pass Nexul sends a browser to a preview with is good for, once.
	passTTL = time.Minute
	// maxPasses bounds the passes nobody has used yet, which only signed-in people make.
	maxPasses = 10_000
	// previewSessionTTL is how long a preview stays open for a browser before it asks Nexul again.
	previewSessionTTL = 12 * time.Hour
	// probeProofTTL is how far the clocks of an uptime check's request and its answer may be apart.
	probeProofTTL = 2 * time.Minute
)

// PreviewEnterPath is where a preview's hostname answers for Nexul instead of the app, to take a pass.
const PreviewEnterPath = "/.nexul/enter"

// PreviewSession is one browser's way into one hostname of a branch copy, tied to the Nexul session it came from.
type PreviewSession struct {
	TokenHash, SessionID, UserID, StackID, Host string
	ExpiresAt                                   time.Time
}

// PreviewSessionRepo keeps the browsers let into previews.
type PreviewSessionRepo interface {
	// SavePreviewSession also drops the ones that have expired by now.
	SavePreviewSession(ctx context.Context, s PreviewSession, now time.Time) error
	// PreviewVisitor is whose browser holds the cookie on host, ErrNotFound when it expired or its Nexul session or account ended.
	PreviewVisitor(ctx context.Context, tokenHash, host string, now time.Time) (userID, stackID string, err error)
}

// previewPass lets a browser that was signed in at Nexul into one hostname, once: the one whose visit began with the nonce that
// asked is the digest of, so a link that is passed on lets nobody in.
type previewPass struct {
	session  PreviewSession
	asked    string
	deadline time.Time
}

// previewLogins is the sign-in in front of previews.
type previewLogins struct {
	repo PreviewSessionRepo
	// session is the id of the Nexul session a request came with, which only the auth domain knows (ADR 0017).
	session func(ctx context.Context) string
	// key proves to a preview's sign-in that a request is the instance's own uptime check, or came through its gateway.
	key    []byte
	mu     sync.Mutex
	passes map[string]previewPass
}

// SetPreviewLogin wires the sign-in in front of previews; unset, no rule can ask for one.
func (s *Service) SetPreviewLogin(repo PreviewSessionRepo, key []byte, session func(ctx context.Context) string) {
	s.logins = &previewLogins{repo: repo, key: key, session: session, passes: map[string]previewPass{}}
}

var errPreviewOnOwnDevice = fmt.Errorf("%w: only a person signed in as themselves opens a preview; a token, an agent's sign-in, an automation or viewing as someone can't", apperrs.ErrForbidden)

// validateLogin holds the switch to rules that make copies with a hostname: a login has nothing to stand in front of elsewhere.
func (r BranchDeployRule) validateLogin() error {
	if !r.RequireLogin || (r.DerivesClone() && r.HostnameTemplate != "") {
		return nil
	}
	return fmt.Errorf("%w: branch deploy rule %q can ask for a sign-in only in front of its own copies, with a hostname template", apperrs.ErrInvalid, r.Pattern)
}

// checkLoginGateways refuses a rule that asks for a sign-in on a network whose gateway cannot ask: a tunnel sends visitors
// straight to the container.
func (s *Service) checkLoginGateways(ctx context.Context, stack *Stack) error {
	for _, r := range stack.BranchDeployRules {
		if !r.RequireLogin {
			continue
		}
		if s.logins == nil {
			return fmt.Errorf("%w: this instance cannot ask for a sign-in in front of previews", apperrs.ErrInvalid)
		}
		if s.gateways == nil {
			continue
		}
		ok, err := s.gateways.NetworkHasProxy(ctx, r.DockerNetwork)
		if err != nil {
			return fmt.Errorf("check gateway for network %s: %w", r.DockerNetwork, err)
		}
		if !ok {
			return fmt.Errorf("%w: branch deploy rule %q's network %q has no proxy gateway, and only one can ask for a sign-in; a tunnel sends visitors straight to the app",
				apperrs.ErrInvalid, r.Pattern, r.DockerNetwork)
		}
	}
	return nil
}

// errOpenOnOwnDevice refuses opening closed previews to anything but a person signed in as themselves.
var errOpenOnOwnDevice = fmt.Errorf("%w: only a person signed in to Nexul as themselves switches off a branch rule's sign-in, in the web app; a token or an agent can switch it on", apperrs.ErrForbidden)

// switchedOff is the patterns whose rule asked for a sign-in in was and no longer does in now.
func switchedOff(was, now []BranchDeployRule) map[string]bool {
	out := map[string]bool{}
	for _, r := range was {
		at := slices.IndexFunc(now, func(n BranchDeployRule) bool { return n.Pattern == r.Pattern })
		if r.RequireLogin && at >= 0 && !now[at].RequireLogin && !now[at].LoginUnsaid {
			out[r.Pattern] = true
		}
	}
	return out
}

// loginChanges is the branch copies that close, whose rule asks for a sign-in, and those that open: only the ones the very rule
// decides that this save switches off, since a rule removed, renamed or put after another says nothing about the copies it closed.
func (s *Service) loginChanges(ctx context.Context, existing, stack *Stack) (closing, opening []*Stack, err error) {
	if stack.DerivedFrom != "" {
		return nil, nil, nil
	}
	copies, err := s.stacks.ListByDerivedFrom(ctx, stack.ID)
	if err != nil {
		return nil, nil, fmt.Errorf("list branch copies of %s: %w", stack.Name, err)
	}
	was, now := existing.BranchDeployRules, stack.BranchDeployRules
	off := switchedOff(was, now)
	for _, c := range copies {
		rule, ok := matchingRule(now, c.Branch)
		if !ok || !rule.DerivesClone() || rule.RequireLogin == c.RequireLogin {
			continue
		}
		if rule.RequireLogin {
			closing = append(closing, c)
			continue
		}
		before, _ := matchingRule(was, c.Branch)
		if before.Pattern == rule.Pattern && off[rule.Pattern] && onlyRule(was, rule.Pattern) && onlyRule(now, rule.Pattern) {
			opening = append(opening, c)
		}
	}
	return closing, opening, nil
}

// onlyRule is whether one rule alone has the pattern: of two alike, nobody can tell which one a save removed.
func onlyRule(rules []BranchDeployRule, pattern string) bool {
	n := 0
	for _, r := range rules {
		if r.Pattern == pattern {
			n++
		}
	}
	return n == 1
}

// keepLogins is now with each rule that does not say whether it asks for a sign-in left as the stored one of its pattern: whoever
// saves something else, from a tab that is behind say, has not switched it off. A rule that lost its hostname can't ask, and still
// does not say so: LoginUnsaid stays, and its copies stay closed.
func keepLogins(was, now []BranchDeployRule) []BranchDeployRule {
	out := slices.Clone(now)
	for i, r := range out {
		if r.LoginUnsaid && r.DerivesClone() && r.HostnameTemplate != "" {
			out[i].RequireLogin = slices.ContainsFunc(was, func(w BranchDeployRule) bool { return w.Pattern == r.Pattern && w.RequireLogin })
			out[i].LoginUnsaid = false
		}
	}
	return out
}

// closeCopies puts the sign-in in front of copies, and refuses while a tunnel serves one of them past it. It looks again once they
// are closed: a hostname added meanwhile either sees that or is seen here, and then the copies it closed are open again.
func (s *Service) closeCopies(ctx context.Context, copies []*Stack) error {
	if len(copies) == 0 {
		return nil
	}
	if err := s.refuseTunnels(ctx, copies); err != nil {
		return err
	}
	closed, err := s.stacks.SetRequireLogin(ctx, stackIDs(copies), true)
	if err != nil {
		return err
	}
	if refused := s.refuseTunnels(ctx, copies); refused != nil {
		_, err := s.stacks.SetRequireLogin(context.WithoutCancel(ctx), closed, false)
		return errors.Join(refused, err)
	}
	return nil
}

func (s *Service) refuseTunnels(ctx context.Context, copies []*Stack) error {
	if s.exposures == nil {
		return nil
	}
	containers, err := s.services.ListByStacks(ctx, stackIDs(copies))
	if err != nil {
		return fmt.Errorf("list the containers of the branch copies: %w", err)
	}
	names := make([]string, 0, len(copies)+len(containers))
	for _, c := range copies {
		names = append(names, c.Slug)
	}
	for _, c := range containers {
		if c.ContainerName != "" {
			names = append(names, c.ContainerName)
		}
	}
	open, err := s.exposures.TunnelHostnames(ctx, stackIDs(copies), names)
	if err != nil {
		return fmt.Errorf("list the tunnel hostnames of the branch copies: %w", err)
	}
	if len(open) == 0 {
		return nil
	}
	return fmt.Errorf("%w: a tunnel sends visitors of %s straight to the app, past the sign-in; remove these hostnames first, and the next push of a branch gives its copy the rule's own again",
		apperrs.ErrConflict, strings.Join(open, ", "))
}

// closeIfAsked closes a copy a push has just made or refreshed when its rule asks for a sign-in by now: the push read the rules
// before, and a switch since then may not have seen the copy. The gateway is told also when the copy was closed already, since an
// earlier try may have got no further.
func (s *Service) closeIfAsked(ctx context.Context, baseID string, c *Stack) error {
	base, err := s.stacks.GetByID(ctx, baseID)
	if err != nil {
		return fmt.Errorf("read the branch rules of %s: %w", c.Name, err)
	}
	rule, ok := matchingRule(base.BranchDeployRules, c.Branch)
	if ok && rule.DerivesClone() && rule.RequireLogin && !c.RequireLogin {
		if err := s.closeCopies(ctx, []*Stack{c}); err != nil {
			return fmt.Errorf("ask for a sign-in in front of %s: %w", c.Name, err)
		}
		c.RequireLogin = true
	}
	if !c.RequireLogin {
		return nil
	}
	return s.syncCopyRoutes(context.WithoutCancel(ctx), []*Stack{c})
}

// tellClosedCopies tells the gateways of every copy of stack that asks for a sign-in, changed by this save or not, of the ones it
// opened, and of stack itself when it is such a copy, on the machine it is leaving too.
func (s *Service) tellClosedCopies(ctx context.Context, existing, stack *Stack, opened []*Stack) error {
	if stack.DerivedFrom != "" {
		// Nothing else of a copy's own changes its routes, and a push that refreshes one tells its gateway itself.
		if !stack.RequireLogin || stack.Machine == existing.Machine {
			return nil
		}
		return s.syncCopyRoutes(ctx, []*Stack{existing, stack})
	}
	copies, err := s.closedCopiesOf(ctx, stack)
	if err != nil {
		return err
	}
	return s.syncCopyRoutes(ctx, slices.Concat(copies, opened))
}

func (s *Service) closedCopiesOf(ctx context.Context, base *Stack) ([]*Stack, error) {
	copies, err := s.stacks.ListByDerivedFrom(ctx, base.ID)
	if err != nil {
		return nil, fmt.Errorf("list branch copies of %s: %w", base.Name, err)
	}
	return slices.DeleteFunc(copies, func(c *Stack) bool { return !c.RequireLogin }), nil
}

// nameOpenTunnels is the error that names the hostnames a tunnel still sends to a closed copy of base, as when the provider refused
// to take back one that was added while the copy closed.
func (s *Service) nameOpenTunnels(ctx context.Context, base *Stack) error {
	if base.DerivedFrom != "" {
		return nil
	}
	copies, err := s.closedCopiesOf(ctx, base)
	if err != nil || len(copies) == 0 {
		return err
	}
	if err := s.refuseTunnels(ctx, copies); err != nil {
		return fmt.Errorf("saved, but %w", err)
	}
	return nil
}

// syncCopyRoutes tells the gateways of every machine that one of copies runs on, which need not be their base's, or that has a
// hostname of one, which stays behind when a copy moves.
func (s *Service) syncCopyRoutes(ctx context.Context, copies []*Stack) error {
	if s.sleeps == nil || len(copies) == 0 {
		return nil
	}
	var machines []string
	for _, c := range copies {
		machines = append(machines, c.Machine)
	}
	if s.exposures != nil {
		routed, err := s.exposures.GatewayMachines(ctx, stackIDs(copies))
		if err != nil {
			return fmt.Errorf("list the gateways of the branch copies: %w", err)
		}
		machines = append(machines, routed...)
	}
	slices.Sort(machines)
	var errs []error
	for _, machine := range slices.Compact(machines) {
		errs = append(errs, s.sleeps.syncRoutes(ctx, machine))
	}
	return errors.Join(errs...)
}

func stackIDs(stacks []*Stack) []string {
	ids := make([]string, 0, len(stacks))
	for _, c := range stacks {
		ids = append(ids, c.ID)
	}
	return ids
}

// PreviewPass answers where to send the browser of a signed-in person who may read the stack: to host, with a pass that opens
// it once for the browser that asked, and there on to the page they asked for.
func (s *Service) PreviewPass(own identity.OwnDevice, containerID, host, to, asked string) (string, error) {
	ctx := own.Context()
	if s.logins == nil {
		return "", fmt.Errorf("%w: previews ask for no sign-in here", apperrs.ErrInvalid)
	}
	container, err := s.services.Get(ctx, containerID)
	if err != nil {
		return "", fmt.Errorf("open preview: %w", err)
	}
	stack, err := s.loadStack(ctx, container.StackID, permissions.StacksRead)
	if err != nil {
		return "", fmt.Errorf("open preview: %w", err)
	}
	host = strings.ToLower(strings.TrimSpace(host))
	routes, err := s.stackRoutes(ctx, stack.ID)
	if err != nil {
		return "", err
	}
	if !slices.ContainsFunc(routes, func(r RequestRoute) bool { return r.ContainerID == containerID && strings.EqualFold(r.Hostname, host) }) {
		return "", fmt.Errorf("%w: %s is not a hostname of this preview", apperrs.ErrNotFound, host)
	}
	if !stack.RequireLogin {
		return "https://" + host + pathOnHost(to), nil
	}
	actor, _ := identity.ActorFromCtx(ctx)
	pass, err := s.logins.issue(PreviewSession{SessionID: s.logins.session(ctx), UserID: actor.ID, StackID: stack.ID, Host: host}, asked, s.now())
	if err != nil {
		return "", err
	}
	return (&url.URL{Scheme: "https", Host: host, Path: PreviewEnterPath, RawQuery: url.Values{"pass": {pass}, "to": {pathOnHost(to)}}.Encode()}).String(), nil
}

// pathOnHost is to when it names a page of the same host, else the front page: a sign-in must not send anyone elsewhere.
func pathOnHost(to string) string {
	u, err := url.Parse(to)
	if err != nil || u.Scheme != "" || u.Host != "" || !strings.HasPrefix(to, "/") || strings.HasPrefix(to, "//") || strings.ContainsAny(to, "\\\r\n\t") {
		return "/"
	}
	return to
}

func (l *previewLogins) issue(session PreviewSession, asked string, now time.Time) (string, error) {
	pass := newPreviewToken()
	l.mu.Lock()
	defer l.mu.Unlock()
	for k, p := range l.passes {
		if !now.Before(p.deadline) {
			delete(l.passes, k)
		}
	}
	if len(l.passes) >= maxPasses {
		return "", fmt.Errorf("%w: too many previews are being opened; try again in a minute", apperrs.ErrRateLimited)
	}
	l.passes[crypto.Digest(pass)] = previewPass{session: session, asked: asked, deadline: now.Add(passTTL)}
	return pass, nil
}

// enter takes a pass on host from the browser that holds nonce, which spends it, and answers the cookie that opens the preview.
func (s *Service) enter(ctx context.Context, containerID, host, pass, nonce string) (string, error) {
	if !s.logins.issued("asked", host, nonce) {
		return "", apperrs.ErrUnauthorized
	}
	now := s.now()
	key := crypto.Digest(pass)
	s.logins.mu.Lock()
	p, ok := s.logins.passes[key]
	delete(s.logins.passes, key)
	s.logins.mu.Unlock()
	if !ok || !now.Before(p.deadline) || p.session.Host != host || p.asked != crypto.Digest(nonce) {
		return "", apperrs.ErrUnauthorized
	}
	container, err := s.services.Get(ctx, containerID)
	if err != nil {
		return "", err
	}
	if container.StackID != p.session.StackID {
		return "", apperrs.ErrUnauthorized
	}
	token := s.logins.token("session", host)
	p.session.TokenHash, p.session.ExpiresAt = crypto.Digest(token), now.Add(previewSessionTTL)
	if err := s.logins.repo.SavePreviewSession(ctx, p.session, now); err != nil {
		return "", err
	}
	return token, nil
}

// admitted says whether the browser that holds token on host may reach the container now: its Nexul session still runs, and its
// person may still read the stack.
func (s *Service) admitted(ctx context.Context, containerID, host, token string) (bool, error) {
	if !s.logins.issued("session", host, token) {
		return false, nil
	}
	userID, stackID, err := s.logins.repo.PreviewVisitor(ctx, crypto.Digest(token), host, s.now())
	if errors.Is(err, apperrs.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	container, err := s.services.Get(ctx, containerID)
	if err != nil || container.StackID != stackID {
		return false, err
	}
	_, err = s.loadStack(identity.WithActor(ctx, identity.Actor{ID: userID}), stackID, permissions.StacksRead)
	if permissions.Refused(err) || errors.Is(err, apperrs.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// token is a random value for host that issued knows as one of its own, so a made-up one is turned away without a read.
func (l *previewLogins) token(use, host string) string {
	random := newPreviewToken()
	return random + "." + l.sign(use, host, random)
}

func (l *previewLogins) issued(use, host, token string) bool {
	random, mac, ok := strings.Cut(token, ".")
	return ok && hmac.Equal([]byte(mac), []byte(l.sign(use, host, random)))
}

func newPreviewToken() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// probeProof is what an uptime check's request to host carries, so that a preview's sign-in lets it through to the app: good for
// that hostname, and for about as long as the request takes.
func (s *Service) probeProof(host string) string {
	if s.logins == nil {
		return ""
	}
	at := strconv.FormatInt(s.now().Unix(), 10)
	return at + "." + s.logins.sign("check", host, at)
}

func (s *Service) isProbe(host, proof string) bool {
	at, mac, ok := strings.Cut(proof, ".")
	sec, err := strconv.ParseInt(at, 10, 64)
	if !ok || err != nil || s.now().Sub(time.Unix(sec, 0)).Abs() > probeProofTTL {
		return false
	}
	return hmac.Equal([]byte(mac), []byte(s.logins.sign("check", host, at)))
}

// GatewayProof is what the gateway of a preview that asks for a sign-in sends the waiting page of the container, so that nobody
// wakes it by asking that page themselves.
func (s *Service) GatewayProof(containerID string) string {
	if s.logins == nil {
		return ""
	}
	return s.logins.sign("gateway", containerID)
}

func (l *previewLogins) sign(parts ...string) string {
	mac := hmac.New(sha256.New, l.key)
	mac.Write([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(mac.Sum(nil))
}
