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
	named := map[string]int{}
	for _, want := range wanted {
		key := s.d.Slug(want.edit.Name) + "\x00" + want.edit.Machine
		if named[key] > 0 {
			return Plan{}, inFile(sy.Path, lineError(want.line, "this stack is on line %d already", named[key]))
		}
		named[key] = want.line
		at := s.find(held, want.edit)
		if at < 0 {
			if err := s.planCreate(ctx, sy.ProjectID, want, &p); err != nil {
				return Plan{}, err
			}
			continue
		}
		cur := held[at]
		held = slices.Delete(held, at, at+1)
		if err := s.planChange(ctx, sy.ProjectID, cur, want, &p); err != nil {
			return Plan{}, err
		}
	}
	for _, left := range held {
		if left.Template == "" {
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

// find is the stack the file means: the one of that name on that machine, else the one whose slug the name would take.
func (s *Service) find(held []Stack, e Edit) int {
	at := slices.IndexFunc(held, func(h Stack) bool { return h.Machine == e.Machine && h.Name == e.Name })
	if at >= 0 {
		return at
	}
	return slices.IndexFunc(held, func(h Stack) bool { return h.Machine == e.Machine && h.Slug == s.d.Slug(e.Name) })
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
	c := Change{Kind: KindChange, Stack: cur.Name, Machine: cur.Machine, Fields: diff(cur, want.edit), edit: want.edit}
	if want.strategy != "" && want.strategy != cur.Strategy {
		c.Fields = append(c.Fields, Field{Name: "strategy", Now: cur.Strategy, File: want.strategy})
	}
	if len(c.Fields) > 0 {
		if err := s.block(ctx, projectID, &c); err != nil {
			return err
		}
		if want.strategy != "" && want.strategy != cur.Strategy {
			c.Blocked = "a file can't change a stack's strategy; do it in the app"
		}
		if cur.Template != "" {
			c.Blocked = "this stack was made from a service template, which a file leaves alone; take it out of the file"
		}
		p.Changes = append(p.Changes, c)
	}
	p.noteEnv(want, cur.Env)
	p.compareRoutes(cur, want.routes)
	return nil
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
	add("repository", cur.Repository, e.Repository)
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
		c := Change{Kind: KindHostname, Stack: cur.Name, Machine: cur.Machine, Hostname: r.Hostname, edit: Edit{StackID: cur.ID}, route: r}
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

// checkRoutes asks about every new hostname at once, since each ask reaches the DNS provider.
func (s *Service) checkRoutes(ctx context.Context, p *Plan) error {
	var names []string
	for _, c := range p.Changes {
		if c.Kind == KindHostname && c.Blocked == "" {
			names = append(names, c.Hostname)
		}
	}
	if len(names) == 0 {
		return nil
	}
	refused, err := s.d.Stacks.CheckHostnames(ctx, names)
	why, ok := "", false
	if err != nil {
		if why, ok = refusal(err); !ok {
			return err
		}
	}
	for i := range p.Changes {
		c := &p.Changes[i]
		if c.Kind == KindHostname && c.Blocked == "" {
			c.Blocked = cmp.Or(why, refused[c.Hostname])
		}
	}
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
