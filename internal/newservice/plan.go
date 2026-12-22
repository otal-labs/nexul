package newservice

import (
	"context"
	"fmt"
	"slices"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
)

// Plan answers what starting the service would make, and why it can't, and makes nothing. A right the caller lacks, or a
// template nothing can be made from, refuses the plan itself.
func (s *Service) Plan(ctx context.Context, projectID string, a Answers) (Plan, error) {
	a, err := a.clean()
	if err != nil {
		return Plan{}, err
	}
	workspaceID, err := s.mayMake(ctx, projectID, a.Hostname != "")
	if err != nil {
		return Plan{}, err
	}
	owner, name := a.template()
	src, c, err := s.source(ctx, projectID, a, owner, name)
	if err != nil {
		return Plan{}, err
	}
	if !src.IsTemplate {
		return Plan{}, fmt.Errorf("%w: %s is not a template repository. Tick Template repository in its settings on GitHub", apperrs.ErrInvalid, a.Template)
	}
	a.Path = c.Path
	if err := a.route(c); err != nil {
		return Plan{}, err
	}
	p := Plan{Answers: a, Notes: []string{}}
	if err := s.planRepository(ctx, workspaceID, &p); err != nil {
		return Plan{}, err
	}
	ask := stackAsk(a, src, c)
	ask.Owner, ask.Repo = "", ""
	if err := s.planStack(ctx, projectID, ask, &p); err != nil {
		return Plan{}, err
	}
	if len(src.Env) > 0 {
		p.Notes = append(p.Notes, fmt.Sprintf("It is not deployed yet: the template names %s. Set them on the stack's Environment page, then deploy.", strings.Join(src.Env, ", ")))
	}
	if len(src.Env) == 0 {
		p.Steps = append(p.Steps, PlanStep{Kind: StepDeploy, Makes: "its first deploy, from " + src.Branch})
	}
	if a.Hostname != "" {
		if err := s.planHostname(ctx, ask, &p); err != nil {
			return Plan{}, err
		}
	}
	p.Blocked = slices.ContainsFunc(p.Steps, func(st PlanStep) bool { return st.Blocked != "" })
	return p, nil
}

func (p Plan) why() string {
	var out []string
	for _, st := range p.Steps {
		if st.Blocked != "" {
			out = append(out, st.Blocked)
		}
	}
	return strings.Join(out, ". ")
}

// source scans owner/name and picks what the answers deploy from it.
func (s *Service) source(ctx context.Context, projectID string, a Answers, owner, name string) (Source, Candidate, error) {
	workspaceID, err := s.d.WorkspaceOf(ctx, projectID)
	if err != nil {
		return Source{}, Candidate{}, err
	}
	src, err := s.d.GitHub.Source(ctx, workspaceID, owner, name)
	if err != nil {
		return Source{}, Candidate{}, err
	}
	if len(src.Candidates) == 0 {
		return src, Candidate{}, fmt.Errorf("%w: %s/%s has no compose file or Dockerfile to deploy", apperrs.ErrInvalid, owner, name)
	}
	if a.Path == "" {
		return src, src.Candidates[0], nil
	}
	at := slices.IndexFunc(src.Candidates, func(c Candidate) bool { return c.Path == a.Path })
	if at < 0 {
		return src, Candidate{}, fmt.Errorf("%w: %s/%s has no %s to deploy", apperrs.ErrInvalid, owner, name, a.Path)
	}
	return src, src.Candidates[at], nil
}

// route fills in the service and port behind the hostname from what the candidate declares.
func (a *Answers) route(c Candidate) error {
	compose := c.Kind == kindCompose
	if a.Hostname == "" || !compose {
		// A Dockerfile's one container is named after the stack.
		a.Service = ""
	}
	if a.Hostname == "" {
		a.Port = 0
		return nil
	}
	svc, err := c.behind(a.Service)
	if err != nil {
		return err
	}
	if compose {
		a.Service = svc.Name
	}
	if a.Port == 0 && len(svc.Ports) > 0 {
		a.Port = svc.Ports[0]
	}
	if a.Port == 0 || (compose && a.Service == "") {
		return fmt.Errorf("%w: %s names no port, so say which service and port %s goes to", apperrs.ErrInvalid, c.Path, a.Hostname)
	}
	return nil
}

// behind is the service called name, or without one the first that names a port, else the only one there is.
func (c Candidate) behind(name string) (CandidateService, error) {
	at := slices.IndexFunc(c.Services, func(s CandidateService) bool {
		return (name == "" && len(s.Ports) > 0) || (name != "" && s.Name == name)
	})
	if at >= 0 {
		return c.Services[at], nil
	}
	if name != "" {
		return CandidateService{}, fmt.Errorf("%w: %s has no service called %s", apperrs.ErrInvalid, c.Path, name)
	}
	if len(c.Services) == 1 {
		return c.Services[0], nil
	}
	return CandidateService{}, nil
}

const kindCompose = "compose"

func stackAsk(a Answers, src Source, c Candidate) StackAsk {
	return StackAsk{Name: a.Name, Machine: a.Machine, Owner: a.Owner, Repo: a.Name, Branch: src.Branch, Kind: c.Kind, Path: c.Path}
}

func (s *Service) planRepository(ctx context.Context, workspaceID string, p *Plan) error {
	account, why, err := s.account(ctx, workspaceID, p.Answers.Owner)
	if err != nil {
		return err
	}
	if account != nil {
		// As GitHub writes it, which is how the project's repositories are compared.
		p.Account, p.Answers.Owner = account, account.Login
	}
	a := p.Answers
	who := "private"
	if a.Public {
		who = "public"
	}
	st := PlanStep{Kind: StepRepository, Makes: fmt.Sprintf("%s, %s, from %s", a.repo(), who, a.Template), Blocked: why}
	if why == "" {
		held, err := s.holder(ctx, a)
		if err != nil {
			return err
		}
		if held != nil {
			st.Blocked = httpx.Message(errTaken(a))
		}
	}
	p.Steps = append(p.Steps, st, PlanStep{Kind: StepAttach, Makes: a.repo() + " in this project"})
	return nil
}

// account is the workspace's GitHub account called login, and why a repository can't be made in it, empty when it can.
func (s *Service) account(ctx context.Context, workspaceID, login string) (*Account, string, error) {
	accounts, err := s.d.GitHub.Accounts(ctx, workspaceID)
	if err != nil {
		return nil, "", err
	}
	at := slices.IndexFunc(accounts, func(a Account) bool { return strings.EqualFold(a.Login, login) })
	if at < 0 {
		names := make([]string, len(accounts))
		for i, a := range accounts {
			names[i] = a.Login
		}
		uses := "it uses none you can see yet"
		if len(names) > 0 {
			uses = "it uses " + strings.Join(names, ", ")
		}
		return nil, fmt.Sprintf("%s is not a GitHub account this workspace uses: %s. An account is used once a project here has one of its repositories", login, uses), nil
	}
	return &accounts[at], accounts[at].missing(), nil
}

// missing says who has to do what before the App can make a repository in the account.
func (a Account) missing() string {
	switch a.Access {
	case AccessKey:
		return "Add the GitHub App's private key first, in Settings under Connectors: without it machines clone with a wider sign-in, which must not be able to delete repositories"
	case AccessApp:
		return fmt.Sprintf("The GitHub App doesn't ask for Administration yet. Its owner sets it to Read and write at %s, then %s accepts it", a.URL, a.Login)
	case AccessAccount:
		return fmt.Sprintf("%s has not accepted the GitHub App's Administration permission. An owner of it accepts at %s", a.Login, a.URL)
	}
	return ""
}

func (s *Service) planStack(ctx context.Context, projectID string, ask StackAsk, p *Plan) error {
	st := PlanStep{Kind: StepStack, Makes: fmt.Sprintf("%s on %s, from %s", ask.Name, ask.Machine, ask.Path)}
	if err := s.d.Builds.CheckStack(ctx, projectID, ask); err != nil {
		why, ok := refusal(err)
		if !ok {
			return err
		}
		st.Blocked = why
	}
	p.Steps = append(p.Steps, st)
	return nil
}

func (s *Service) planHostname(ctx context.Context, stack StackAsk, p *Plan) error {
	a := p.Answers
	to := a.Name
	if a.Service != "" {
		to = a.Service
	}
	st := PlanStep{Kind: StepHostname, Makes: fmt.Sprintf("%s, to %s:%d", a.Hostname, to, a.Port)}
	ans, err := s.d.Builds.CheckHostname(ctx, HostnameAsk{Stack: stack, Hostname: a.Hostname, Service: a.Service, Port: a.Port})
	if err != nil {
		why, ok := refusal(err)
		if !ok {
			return err
		}
		ans.Refused = why
	}
	if ans.Unread {
		p.Notes = append(p.Notes, fmt.Sprintf("%s may fail: %s. The rest is made, and you can try it again.", a.Hostname, ans.Refused))
		ans.Refused = ""
	}
	st.Blocked = ans.Refused
	if ans.Starts != "" {
		p.Notes = append(p.Notes, ans.Starts+".")
	}
	if ans.Replaces != "" {
		p.Notes = append(p.Notes, fmt.Sprintf("%s answers at %s now; this takes its place there.", ans.Replaces, a.Hostname))
	}
	p.Steps = append(p.Steps, st)
	return nil
}

// refusal is the message of an answer the caller can act on; false for a failure of ours, which must not read as one.
func refusal(err error) (string, bool) {
	status, _, message := httpx.Answer(err)
	return message, status < 500
}
