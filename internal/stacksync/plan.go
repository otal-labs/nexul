package stacksync

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
)

// refusal is the message of an answer the caller can act on; false for a failure of ours, which must not read as one.
func refusal(err error) (string, bool) {
	for _, sentinel := range []error{apperrs.ErrInvalid, apperrs.ErrForbidden, apperrs.ErrNotFound, apperrs.ErrConflict} {
		if errors.Is(err, sentinel) {
			return httpx.Message(err), true
		}
	}
	return "", false
}

// inFile names the file a refusal is about.
func inFile(path string, err error) error {
	return fmt.Errorf("%w: %s: %s", apperrs.ErrInvalid, path, httpx.Message(err))
}

// makePlan compares the file with the project's stacks as ctx's person sees them, and writes nothing.
func (s *Service) makePlan(ctx context.Context, sy Sync, text []byte) (Plan, error) {
	wanted, err := parseFile(text)
	if err != nil {
		return Plan{}, inFile(sy.Path, err)
	}
	held, err := s.d.Stacks.List(ctx, sy.ProjectID)
	if err != nil {
		return Plan{}, err
	}
	p := Plan{Repository: sy.Owner + "/" + sy.Repo, Path: sy.Path, Changes: []Change{}, Unlisted: []Unlisted{}, Notes: []string{}}
	matched, err := s.match(held, wanted)
	if err != nil {
		return Plan{}, inFile(sy.Path, err)
	}
	taken := make([]bool, len(held))
	for i, want := range wanted {
		at := matched[i]
		if at < 0 {
			if err := s.planCreate(ctx, sy.ProjectID, want, &p); err != nil {
				return Plan{}, err
			}
			continue
		}
		taken[at] = true
		if slices.ContainsFunc(held, func(h Stack) bool { return h.ID != held[at].ID && names(h, want.edit) }) {
			p.leave(held[at], "two stacks have this name on this machine, so the file can't say which it means; rename one in the app")
			continue
		}
		if err := s.planChange(ctx, sy.ProjectID, held[at], want, &p); err != nil {
			return Plan{}, err
		}
	}
	for i, left := range held {
		if left.Template == "" && !taken[i] {
			p.Unlisted = append(p.Unlisted, Unlisted{Stack: left.Name, Machine: left.Machine})
		}
	}
	if err := s.checkRoutes(ctx, &p); err != nil {
		return Plan{}, err
	}
	p.Blocked = slices.ContainsFunc(p.Changes, func(c Change) bool { return c.Blocked != "" })
	p.Digest, err = digest(p, text)
	return p, err
}

func names(h Stack, e Edit) bool { return h.Machine == e.Machine && h.Name == e.Name }

// match is the index in held of the stack each entry means, -1 for one to create. Every name is matched before any slug:
// a renamed stack keeps its first slug, so an entry of the old name must not take it from the entry that names it now.
func (s *Service) match(held []Stack, wanted []fileStack) ([]int, error) {
	out := make([]int, len(wanted))
	for i, want := range wanted {
		if first := slices.IndexFunc(wanted[:i], func(w fileStack) bool { return w.edit.Name == want.edit.Name && w.edit.Machine == want.edit.Machine }); first >= 0 {
			return nil, lineError(want.line, "this stack is on line %d already", wanted[first].line)
		}
		out[i] = slices.IndexFunc(held, func(h Stack) bool { return names(h, want.edit) })
	}
	// A stack or a slug goes to one entry: the second of two new names that make one slug could never be created.
	slugs := map[string]int{}
	for i, want := range wanted {
		if out[i] >= 0 {
			continue
		}
		slug := s.d.Slug(want.edit.Name)
		if line := slugs[slug+"\x00"+want.edit.Machine]; line > 0 {
			return nil, lineError(want.line, "this name is too close to the one on line %d", line)
		}
		slugs[slug+"\x00"+want.edit.Machine] = want.line
		at := slices.IndexFunc(held, func(h Stack) bool { return h.Machine == want.edit.Machine && h.Slug == slug })
		if at >= 0 && !slices.Contains(out, at) {
			out[i] = at
		}
	}
	return out, nil
}

func (s *Service) planCreate(ctx context.Context, projectID string, want fileStack, p *Plan) error {
	if want.edit.Compose == nil {
		compose := "docker-compose.yml"
		want.edit.Compose = &compose
	}
	c := Change{Kind: KindCreate, Stack: want.edit.Name, Machine: want.edit.Machine, Fields: diff(Stack{Name: want.edit.Name}, want.edit), edit: want.edit}
	if err := s.block(ctx, projectID, &c); err != nil {
		return err
	}
	if want.strategy == "run" {
		c.Blocked = "a run stack is created in the app: its network is not in the file, as it could be another project's"
	}
	p.Changes = append(p.Changes, c)
	p.noteEnv(want, nil)
	for _, r := range want.routes {
		p.Notes = append(p.Notes, fmt.Sprintf("%s waits: deploy %s once it is created, then compare again.", r.Hostname, want.edit.Name))
	}
	return nil
}

func (s *Service) planChange(ctx context.Context, projectID string, cur Stack, want fileStack, p *Plan) error {
	want.edit.StackID = cur.ID
	if cur.Template != "" {
		p.leave(cur, "this stack was made from a service template, which a file leaves alone, its hostnames too; take it out of the file")
		return nil
	}
	if cur.Imported && want.edit.Repository != nil {
		p.Notes = append(p.Notes, fmt.Sprintf("%s was started outside Nexul. With a repository it is Nexul's: it can be redeployed, and deleting it removes its containers.", cur.Name))
	}
	c := Change{Kind: KindChange, Stack: cur.Name, Machine: cur.Machine, Fields: diff(cur, want.edit), edit: want.edit}
	if want.strategy != "" && want.strategy != cur.Strategy {
		c.Fields = append(c.Fields, Field{Name: "strategy", Now: cur.Strategy, File: want.strategy})
	}
	if len(c.Fields) > 0 {
		if err := s.block(ctx, projectID, &c); err != nil {
			return err
		}
		if want.strategy != "" && want.strategy != cur.Strategy {
			c.Blocked = "a file can't change a stack's strategy, since its old containers would run on beside the new ones: make a new stack, move the hostnames to it, then delete this one"
		}
		p.Changes = append(p.Changes, c)
	}
	p.noteEnv(want, cur.Env)
	p.compareRoutes(cur, want.routes)
	return nil
}

// leave holds the plan back over a stack a file has no say in.
func (p *Plan) leave(cur Stack, why string) {
	p.Changes = append(p.Changes, Change{Kind: KindChange, Stack: cur.Name, Machine: cur.Machine, Fields: []Field{}, Blocked: why})
}

// block asks whether the caller could make the change now, and keeps the refusal on it.
func (s *Service) block(ctx context.Context, projectID string, c *Change) error {
	err := s.d.Stacks.Check(ctx, projectID, c.edit)
	if err == nil {
		return nil
	}
	why, ok := refusal(err)
	if !ok {
		return err
	}
	c.Blocked = why
	return nil
}

func diff(cur Stack, e Edit) []Field {
	out := []Field{}
	add := func(name, now string, file *string) {
		if file != nil && *file != now {
			out = append(out, Field{Name: name, Now: now, File: *file})
		}
	}
	add("name", cur.Name, &e.Name)
	// A host's names ignore capitals, and the stack holds the ones its project's repository has.
	if e.Repository != nil && !strings.EqualFold(cur.Repository, *e.Repository) {
		add("repository", cur.Repository, e.Repository)
	}
	add("branch", cur.Branch, e.Branch)
	add("compose_path", cur.Compose, e.Compose)
	add("dockerfile", cur.Dockerfile, e.Dockerfile)
	if e.Ports != nil {
		ports := strings.Join(*e.Ports, ", ")
		add("ports", strings.Join(cur.Ports, ", "), &ports)
	}
	return out
}

// noteEnv says which variables a person has to look at: a file names them and never sets, empties or removes one.
func (p *Plan) noteEnv(want fileStack, have []string) {
	for _, name := range want.env {
		if !slices.Contains(have, name) {
			p.Notes = append(p.Notes, fmt.Sprintf("%s has no %s yet: set its value in the app.", want.edit.Name, name))
		}
	}
	for _, name := range have {
		if len(want.env) > 0 && !slices.Contains(want.env, name) {
			p.Notes = append(p.Notes, fmt.Sprintf("%s has %s, which the file doesn't name; it stays.", want.edit.Name, name))
		}
	}
}

func (p *Plan) compareRoutes(cur Stack, want []Route) {
	for _, r := range want {
		c := Change{Kind: KindHostname, Stack: cur.Name, Machine: cur.Machine, Hostname: r.Hostname, ask: HostnameAsk{StackID: cur.ID, Route: r}}
		at := slices.IndexFunc(cur.Routes, func(h Route) bool { return h.Hostname == r.Hostname })
		if at >= 0 {
			now := cur.Routes[at]
			if now.Port == r.Port && cmp.Or(now.Service, r.Service) == r.Service {
				continue
			}
			c.Fields = []Field{{Name: "goes to", Now: fmt.Sprintf("%s:%d", now.Service, now.Port), File: fmt.Sprintf("%s:%d", r.Service, r.Port)}}
			c.Blocked = "moving a hostname takes it down first, which a file never does; remove it in the app, then compare again"
			p.Changes = append(p.Changes, c)
			continue
		}
		if !slices.Contains(cur.Services, r.Service) {
			p.Notes = append(p.Notes, fmt.Sprintf("%s waits: %s has no service called %s yet. Deploy it, then compare again.", r.Hostname, cur.Name, r.Service))
			continue
		}
		c.Fields = []Field{{Name: "goes to", File: fmt.Sprintf("%s:%d", r.Service, r.Port)}}
		p.Changes = append(p.Changes, c)
	}
	for _, h := range cur.Routes {
		if !slices.ContainsFunc(want, func(r Route) bool { return r.Hostname == h.Hostname }) {
			p.Unlisted = append(p.Unlisted, Unlisted{Stack: cur.Name, Machine: cur.Machine, Hostname: h.Hostname})
		}
	}
}

// checkRoutes asks about every new hostname at once and in order, as an earlier one's gateway serves the ones after it.
func (s *Service) checkRoutes(ctx context.Context, p *Plan) error {
	asked := func(c Change) bool { return c.Kind == KindHostname && c.Blocked == "" }
	var asks []HostnameAsk
	for _, c := range p.Changes {
		if asked(c) {
			asks = append(asks, c.ask)
		}
	}
	if len(asks) == 0 {
		return nil
	}
	answers, err := s.d.Stacks.CheckHostnames(ctx, asks)
	if err != nil {
		why, ok := refusal(err)
		if !ok {
			return err
		}
		answers = slices.Repeat([]HostnameAnswer{{Refused: why}}, len(asks))
	}
	kept := p.Changes[:0]
	for _, c := range p.Changes {
		if asked(c) {
			a := answers[0]
			answers = answers[1:]
			if a.Waits != "" {
				p.Notes = append(p.Notes, fmt.Sprintf("%s waits: %s", c.Hostname, a.Waits))
				continue
			}
			c.Blocked, c.Starts = a.Refused, a.Starts
			if a.Replaces != "" {
				c.Fields[0].Now = "whatever " + a.Replaces + " does"
			}
		}
		kept = append(kept, c)
	}
	p.Changes = kept
	return nil
}

func digest(p Plan, text []byte) (string, error) {
	b, err := json.Marshal(p)
	if err != nil {
		return "", fmt.Errorf("digest the plan: %w", err)
	}
	h := sha256.New()
	_, _ = h.Write(b)
	_, _ = h.Write(text)
	return hex.EncodeToString(h.Sum(nil)), nil
}
