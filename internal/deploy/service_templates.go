package deploy

import (
	"crypto/rand"
	"embed"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"go.yaml.in/yaml/v3"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/redact"
	"github.com/otal-labs/nexul/internal/platform/secretref"
)

// ServiceTemplate is one bundled compose file with the form that fills it in (ADR 0370).
type ServiceTemplate struct {
	ID          string `json:"id" yaml:"-"`
	Title       string `json:"title"`
	Description string `json:"description"`
	// Service is the compose service other stacks reach, on Port.
	Service    string             `json:"service"`
	Port       int                `json:"port"`
	Images     []string           `json:"images" yaml:"-"`
	Volumes    []string           `json:"volumes" yaml:"-"`
	Backup     string             `json:"backup" jsonschema:"What a backup means for it."`
	FirstSteps string             `json:"first_steps" yaml:"first_steps" jsonschema:"What to do once it runs."`
	Variables  []TemplateVariable `json:"variables"`

	compose  string
	declared map[string]Declared
}

// TemplateVariable is one value a template's compose file reads from the stack's environment.
type TemplateVariable struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Hint     string `json:"hint,omitempty"`
	Default  string `json:"default,omitempty"`
	Secret   bool   `json:"secret,omitempty" jsonschema:"Left out, the server generates it."`
	Optional bool   `json:"optional,omitempty"`
}

// The two variables every template takes; its compose file marks the lines each needs with "# if <name>".
const (
	templateNetwork  = "APP_NETWORK"
	templateHostPort = "HOST_PORT"
)

var sharedTemplateVariables = []TemplateVariable{
	{Name: templateNetwork, Label: "Join a Docker network", Optional: true,
		Hint: "Your app's network, such as web_default. Containers on it reach this stack by its name."},
	{Name: templateHostPort, Label: "Host port", Optional: true,
		Hint: "Opens it to everyone who can reach the machine. Leave it empty to keep it on Docker networks."},
}

//go:embed servicetemplates/*.yaml
var serviceTemplateFiles embed.FS

var loadServiceTemplates = sync.OnceValues(func() ([]ServiceTemplate, error) {
	files, err := serviceTemplateFiles.ReadDir("servicetemplates")
	if err != nil {
		return nil, fmt.Errorf("read service templates: %w", err)
	}
	out := make([]ServiceTemplate, 0, len(files))
	for _, f := range files {
		text, err := serviceTemplateFiles.ReadFile("servicetemplates/" + f.Name())
		if err != nil {
			return nil, fmt.Errorf("read service template %s: %w", f.Name(), err)
		}
		t, err := parseServiceTemplate(strings.TrimSuffix(f.Name(), path.Ext(f.Name())), text)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
})

func parseServiceTemplate(id string, text []byte) (ServiceTemplate, error) {
	var file struct {
		Template ServiceTemplate `yaml:"x-nexul"`
		Services map[string]struct {
			Image string `yaml:"image"`
		} `yaml:"services"`
		Volumes map[string]any `yaml:"volumes"`
	}
	if err := yaml.Unmarshal(text, &file); err != nil {
		return ServiceTemplate{}, fmt.Errorf("parse service template %s: %w", id, err)
	}
	t := file.Template
	t.ID, t.compose, t.declared = id, string(text), map[string]Declared{}
	t.Volumes = append([]string{}, slices.Sorted(maps.Keys(file.Volumes))...)
	t.Variables = append(t.Variables, sharedTemplateVariables...)
	for _, name := range slices.Sorted(maps.Keys(file.Services)) {
		d := Declared{Image: file.Services[name].Image}
		if name == t.Service {
			d.Ports = []string{strconv.Itoa(t.Port)}
		}
		t.declared[name] = d
		t.Images = append(t.Images, d.Image)
	}
	return t, nil
}

// ServiceTemplates lists the bundled templates; they ship in the binary, so every signed-in caller reads the same ten.
func (s *Service) ServiceTemplates() ([]ServiceTemplate, error) { return loadServiceTemplates() }

// fillFromTemplate turns a stack that names a template into the compose stack it describes. The compose file is copied
// onto the stack, so a later Nexul with a newer template never changes what this stack runs.
func fillFromTemplate(stack Stack) (Stack, map[string]Declared, error) {
	all, err := loadServiceTemplates()
	if err != nil {
		return stack, nil, err
	}
	i := slices.IndexFunc(all, func(t ServiceTemplate) bool { return t.ID == stack.Template })
	if i < 0 {
		names := make([]string, len(all))
		for i, t := range all {
			names[i] = t.ID
		}
		return stack, nil, fmt.Errorf("%w: there is no template %q; the templates are %s", apperrs.ErrInvalid, stack.Template, strings.Join(names, ", "))
	}
	t := all[i]
	if stack.ProjectID == "" {
		return stack, nil, fmt.Errorf("%w: a stack made from a template needs a project", apperrs.ErrInvalid)
	}
	if stack.BuildSource != nil || stack.ComposePath != "" || stack.DockerNetwork != "" || len(stack.BranchDeployRules) > 0 || len(stack.Ports) > 0 || len(stack.Mounts) > 0 || len(stack.Command) > 0 {
		return stack, nil, fmt.Errorf("%w: a stack made from a template takes only a name, a machine and the template's variables", apperrs.ErrInvalid)
	}
	if stack.Env, err = t.fill(stack.Env); err != nil {
		return stack, nil, err
	}
	stack.Strategy, stack.ComposeFile = StrategyCompose, t.compose
	return stack, t.declared, nil
}

// These hold typed values to what an .env file, a compose file and a connection address all take as they are.
var (
	templateValue   = regexp.MustCompile(`^[A-Za-z0-9._~@:/+-]{1,200}$`)
	templateSecret  = regexp.MustCompile(`^[A-Za-z0-9._~-]{8,200}$`)
	templateNetName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)
)

// fill checks values against the template's variables, applies the defaults and generates each secret left out.
func (t ServiceTemplate) fill(values map[string]string) (map[string]string, error) {
	env := make(map[string]string, len(t.Variables))
	for _, v := range t.Variables {
		value := strings.TrimSpace(values[v.Name])
		if value == "" && v.Secret {
			value = rand.Text()
			redact.Learn(value)
		}
		if value == "" {
			value = v.Default
		}
		if value == "" && v.Optional {
			continue
		}
		if err := v.check(value); err != nil {
			return nil, err
		}
		env[v.Name] = value
	}
	for _, name := range slices.Sorted(maps.Keys(values)) {
		if !slices.ContainsFunc(t.Variables, func(v TemplateVariable) bool { return v.Name == name }) {
			return nil, fmt.Errorf("%w: the %s template has no variable %s", apperrs.ErrInvalid, t.ID, name)
		}
	}
	return env, nil
}

func (v TemplateVariable) check(value string) error {
	if value == "" {
		return fmt.Errorf("%w: %s (%s) is required", apperrs.ErrInvalid, v.Label, v.Name)
	}
	if kind, _ := secretref.Parse(value); kind != secretref.Literal {
		return secretref.Check(v.Name, value)
	}
	port, err := strconv.Atoi(value)
	switch {
	case v.Name == templateHostPort && (err != nil || port < 1 || port > 65535):
		return fmt.Errorf("%w: %s must be a port from 1 to 65535", apperrs.ErrInvalid, v.Name)
	case v.Name == templateNetwork && !templateNetName.MatchString(value):
		return fmt.Errorf("%w: %s must be a Docker network's name", apperrs.ErrInvalid, v.Name)
	case v.Secret && !templateSecret.MatchString(value):
		return fmt.Errorf("%w: %s takes 8 to 200 letters, digits and . _ ~ -, or leave it out to have one made", apperrs.ErrInvalid, v.Name)
	case !templateValue.MatchString(value):
		return fmt.Errorf("%w: %s takes letters, digits and . _ ~ @ : / + -", apperrs.ErrInvalid, v.Name)
	}
	return nil
}

// composeFor drops the lines of a template's compose file whose variable the stack leaves empty, so the network and the
// host port can be set or cleared in the stack's environment later.
func composeFor(file string, env map[string]string) string {
	var b strings.Builder
	for line := range strings.Lines(file) {
		_, name, marked := strings.Cut(line, "# if ")
		if marked && env[strings.TrimSpace(name)] == "" {
			continue
		}
		b.WriteString(line)
	}
	return b.String()
}
