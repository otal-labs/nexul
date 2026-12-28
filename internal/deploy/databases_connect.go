package deploy

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// DefaultDatabaseVariable is the variable an app gets the connection string in unless another is named.
const DefaultDatabaseVariable = "DATABASE_URL"

// machineAddress stands where a person puts the address they reach the machine at, which Nexul does not know.
const machineAddress = "MACHINE_ADDRESS"

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,99}$`)

// DatabaseConnection is how a stack's database is reached. Its URLs hold the password, so it goes to whoever is sent the
// stack's env values and to nobody else, and over MCP not at all.
type DatabaseConnection struct {
	Engine string `json:"engine"`
	// Inside is for containers on Network of the same machine.
	Inside  string `json:"inside"`
	Network string `json:"network"`
	// Outside goes through the port the machine publishes, with MACHINE_ADDRESS where its address belongs; empty when none is.
	Outside  string `json:"outside,omitempty"`
	HostPort string `json:"host_port,omitempty"`
	Machine  string `json:"machine"`
	// FromManager names the variables a secrets manager holds, which stand in the URLs by name.
	FromManager []string `json:"from_manager,omitempty"`
}

// DatabaseUser is a stack whose environment names the database, which a restore cuts off for a moment.
type DatabaseUser struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ConnectInput hands a database's connection string to an app stack.
type ConnectInput struct {
	StackID string `json:"stack_id" jsonschema:"The app's; same project, same machine."`
	// Variable is DATABASE_URL when empty.
	Variable string `json:"variable,omitempty" jsonschema:"DATABASE_URL by default."`
	Replace  bool   `json:"replace,omitempty" jsonschema:"Overwrites a set one."`
}

// Connected is what handing over a connection string changed. The app reads it at its next deploy.
type Connected struct {
	StackID  string `json:"stack_id"`
	Variable string `json:"variable"`
	Network  string `json:"network"`
	// DatabaseDeploy is the deploy that puts the database on the app's network, nil when it was on it already.
	DatabaseDeploy *Deploy `json:"database_deploy,omitempty"`
}

var errConnectionOnOwnDevice = fmt.Errorf("%w: the connection string holds the password, so it is shown only in the web app, signed in as yourself; connect hands it to an app without showing it", apperrs.ErrForbidden)

// DatabaseConnection returns the strings to a person on their own device who may read the stack's env values.
func (s *Service) DatabaseConnection(own identity.OwnDevice, stackID string) (*DatabaseConnection, error) {
	ctx := own.Context()
	stack, err := s.loadStack(ctx, stackID, permissions.StacksWrite)
	if err != nil {
		return nil, fmt.Errorf("the connection string of %s: %w", stackID, err)
	}
	if err := cmp.Or(s.requireWhereItRuns(ctx, stack), stack.requireEnv()); err != nil {
		return nil, fmt.Errorf("the connection string of %s: %w", stackID, err)
	}
	engine, settings, err := s.databaseOf(ctx, stack)
	if err != nil {
		return nil, err
	}
	out := engine.connection(stack, settings.Service)
	out.Machine, err = s.runsOn(ctx, stack)
	return &out, err
}

func (e databaseEngine) connection(stack *Stack, service string) DatabaseConnection {
	out := DatabaseConnection{Engine: e.id, Machine: stack.Machine, Network: stack.DefaultNetwork(), HostPort: stack.Env[templateHostPort]}
	value := func(name string) string {
		v := stack.Env[name]
		if isReference(v) {
			out.FromManager = append(out.FromManager, name)
			return name
		}
		return v
	}
	user := cmp.Or(value(e.user), "postgres")
	login, database := url.UserPassword(user, value(e.pass)), cmp.Or(value(e.name), user)
	at := func(host, port string) string {
		return (&url.URL{Scheme: e.scheme, User: login, Host: net.JoinHostPort(host, port), Path: "/" + database}).String()
	}
	// On its own network a container is known by its service, on the app's by the stack (servicetemplates).
	host := service
	if joined := stack.Env[templateNetwork]; joined != "" {
		out.Network, host = joined, stack.Slug
	}
	out.Inside = at(host, strconv.Itoa(e.port))
	if out.HostPort != "" {
		out.Outside = at(machineAddress, out.HostPort)
	}
	return out
}

// DatabaseUsers are the stacks of the database's project whose environment names it, as far as the caller may read them; more
// counts the ones they may not.
func (s *Service) DatabaseUsers(ctx context.Context, stackID string) (users []DatabaseUser, more int, err error) {
	stack, err := s.loadStack(ctx, stackID, permissions.StacksRead)
	if err != nil {
		return nil, 0, fmt.Errorf("get stack %s: %w", stackID, err)
	}
	engine, _, err := s.databaseOf(ctx, stack)
	if err != nil {
		return nil, 0, err
	}
	stacks, err := s.stacks.ListByProject(ctx, stack.ProjectID)
	if err != nil {
		return nil, 0, err
	}
	password := stack.Env[engine.pass]
	names := func(v string) bool { return namesDatabase(v, stack.Slug, password) }
	for _, other := range stacks {
		if other.ID == stack.ID || !slices.ContainsFunc(slices.Collect(maps.Values(other.Env)), names) {
			continue
		}
		err := s.requireStack(ctx, other, permissions.StacksRead)
		if permissions.Refused(err) {
			more++
			continue
		}
		if err != nil {
			return nil, 0, err
		}
		users = append(users, DatabaseUser{ID: other.ID, Name: other.Name})
	}
	return users, more, nil
}

// namesDatabase reports whether an environment value is the database's password, or a connection string to it. A value that
// merely contains the password is no match, or whoever sets the password could guess at other stacks' values piece by piece.
func namesDatabase(value, slug, password string) bool {
	if len(password) >= 8 && value == password {
		return true
	}
	u, err := url.Parse(value)
	if err != nil || u.User == nil {
		return false
	}
	given, _ := u.User.Password()
	return u.Hostname() == slug || (len(password) >= 8 && given == password)
}

// ConnectDatabase puts the database's connection string into an app stack's environment and the database on the app's
// network. It takes the rights of changing and deploying both, and answers no value.
func (s *Service) ConnectDatabase(ctx context.Context, stackID string, in ConnectInput) (*Connected, error) {
	stack, engine, settings, err := s.databaseStack(ctx, stackID)
	if err != nil {
		return nil, err
	}
	app, err := s.loadStack(ctx, in.StackID, permissions.StacksWrite)
	if err != nil {
		return nil, fmt.Errorf("the app's stack %s: %w", in.StackID, err)
	}
	in.Variable = cmp.Or(strings.TrimSpace(in.Variable), DefaultDatabaseVariable)
	network, err := connectable(stack, app, in)
	if err != nil {
		return nil, err
	}
	out := &Connected{StackID: app.ID, Variable: in.Variable, Network: network}
	joined := *stack
	joined.Env = withEnv(stack.Env, templateNetwork, network)
	conn := engine.connection(&joined, settings.Service)
	if len(conn.FromManager) > 0 {
		return nil, fmt.Errorf("%w: %s is in a secrets manager, so Nexul cannot write the connection string; give the app the same references", apperrs.ErrInvalid, strings.Join(conn.FromManager, " and "))
	}
	// The app first: a deploy of the database that is refused then leaves a variable that says where it will be.
	_, err = s.ChangeStack(ctx, app.ID, func(cur Stack) (Stack, error) {
		if _, err := connectable(stack, &cur, in); err != nil {
			return cur, err
		}
		cur.Env = withEnv(cur.Env, in.Variable, conn.Inside)
		return cur, nil
	})
	if err != nil {
		return nil, fmt.Errorf("give %s its %s: %w", app.Name, in.Variable, err)
	}
	if stack.Env[templateNetwork] == network {
		return out, nil
	}
	_, err = s.ChangeStack(ctx, stack.ID, func(cur Stack) (Stack, error) {
		cur.Env = withEnv(cur.Env, templateNetwork, network)
		return cur, nil
	})
	if err != nil {
		return nil, fmt.Errorf("%s has its %s, but %s could not join %s: %w", app.Name, in.Variable, stack.Name, network, err)
	}
	out.DatabaseDeploy, err = s.Deploy(ctx, DeployRequest{StackID: stack.ID, TriggeredBy: identity.ActorID(ctx)})
	if err != nil {
		return nil, fmt.Errorf("%s has its %s, but %s has to be deployed to join %s: %w", app.Name, in.Variable, stack.Name, network, err)
	}
	return out, nil
}

// connectable is the network an app and the database meet on, or why they cannot.
func connectable(stack, app *Stack, in ConnectInput) (string, error) {
	invalid := func(format string, args ...any) error {
		return fmt.Errorf("%w: "+format, append([]any{apperrs.ErrInvalid}, args...)...)
	}
	if app.ID == stack.ID {
		return "", invalid("a database does not connect to itself")
	}
	if app.ProjectID != stack.ProjectID {
		return "", invalid("%s is in another project; a connection string stays in the project its database is in", app.Name)
	}
	if app.Machine != stack.Machine {
		return "", invalid("%s runs on %s and the database on %s; containers meet only on one machine, so use the string for outside it", app.Name, app.Machine, stack.Machine)
	}
	if app.DerivedFrom != "" {
		return "", invalid("%s is a branch copy; connect the stack it copies", app.Name)
	}
	if stack.Template == "" {
		return "", invalid("%s deploys its own compose file, so its networks are set there", stack.Name)
	}
	if !envName.MatchString(in.Variable) {
		return "", invalid("a variable's name takes letters, digits and _")
	}
	if app.Env[in.Variable] != "" && !in.Replace {
		return "", fmt.Errorf("%w: %s already has a %s; replace it, or name another variable", apperrs.ErrConflict, app.Name, in.Variable)
	}
	if err := cmp.Or(stack.requireEnv(), app.requireEnv()); err != nil {
		return "", err
	}
	network := app.DefaultNetwork()
	if network == "" {
		return "", invalid("%s has no Docker network", app.Name)
	}
	if on := stack.Env[templateNetwork]; on != "" && on != network {
		return "", invalid("the database is on the network %s and %s is on %s; a database joins one app's network, so put both apps on it", on, app.Name, network)
	}
	return network, nil
}

func withEnv(env map[string]string, name, value string) map[string]string {
	out := map[string]string{name: value}
	for k, v := range env {
		if k != name {
			out[k] = v
		}
	}
	return out
}

// databaseForAgent is what stack_get shows of a stack's database: no connection string, and nil for a stack with none.
func (s *Service) databaseForAgent(ctx context.Context, stackID string) (*StackDatabase, error) {
	out, err := s.Database(ctx, stackID)
	if errors.Is(err, errNoDatabase) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out.Dumps = out.Dumps[:min(10, len(out.Dumps))]
	out.UsedBy, _, err = s.DatabaseUsers(ctx, stackID)
	return out, err
}
