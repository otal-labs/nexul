package deploy_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/storage"
)

// requested is the newest deploy.requested waiting in the outbox.
func requested(t *testing.T, store *storage.Store) deploy.DeployRequestedEvent {
	t.Helper()
	pending, err := store.Outbox.Unpublished(t.Context(), 100)
	require.NoError(t, err)
	var ev deploy.DeployRequestedEvent
	for _, e := range pending {
		if e.Topic == deploy.TopicDeployRequested {
			ev = deploy.DeployRequestedEvent{}
			require.NoError(t, json.Unmarshal(e.Payload, &ev))
		}
	}
	return ev
}

func postgresStack(env map[string]string) deploy.Stack {
	return deploy.Stack{ProjectID: "project-general", Name: "Shop DB", Machine: "prod-1", Template: "postgres", Env: env}
}

func TestCreateStackFromTemplate_RefusesWhatItCannotFillAndMakesNoStack(t *testing.T) {
	store := openStore(t)
	svc := newService(t, store)
	for name, tt := range map[string]struct {
		change func(*deploy.Stack)
		says   string
	}{
		"an unknown template":              {func(s *deploy.Stack) { s.Template = "oracle" }, `no template "oracle"; the templates are adminer`},
		"no project":                       {func(s *deploy.Stack) { s.ProjectID = "" }, "needs a project"},
		"a repository beside the template": {func(s *deploy.Stack) { s.BuildSource = &deploy.BuildSource{RepoOwner: "acme", RepoName: "web"} }, "only a name, a machine"},
		"a variable it does not have":      {func(s *deploy.Stack) { s.Env = map[string]string{"POSTGRES_PASWORD": "hunter2hunter2"} }, "no variable POSTGRES_PASWORD"},
		"a value that starts a new line":   {func(s *deploy.Stack) { s.Env = map[string]string{"POSTGRES_DB": "app\nHOST_PORT=5432"} }, "POSTGRES_DB takes letters"},
		"a value compose would expand":     {func(s *deploy.Stack) { s.Env = map[string]string{"POSTGRES_USER": "${HOME}"} }, "POSTGRES_USER takes letters"},
		"a short password":                 {func(s *deploy.Stack) { s.Env = map[string]string{"POSTGRES_PASSWORD": "short"} }, "POSTGRES_PASSWORD takes 8 to 200"},
		"a host port out of range":         {func(s *deploy.Stack) { s.Env = map[string]string{"HOST_PORT": "70000"} }, "HOST_PORT must be a port"},
		"a broken secret reference":        {func(s *deploy.Stack) { s.Env = map[string]string{"POSTGRES_PASSWORD": "op://vault"} }, "POSTGRES_PASSWORD is not a valid secret reference"},
	} {
		t.Run(name, func(t *testing.T) {
			in := postgresStack(nil)
			tt.change(&in)
			_, _, err := svc.CreateStackWithOptions(t.Context(), in, nil, deploy.CreateStackOptions{Deploy: true})
			require.ErrorIs(t, err, apperrs.ErrInvalid)
			assert.ErrorContains(t, err, tt.says)
			assert.NotContains(t, err.Error(), "hunter2hunter2")
		})
	}
	stacks, err := svc.ListStacks(t.Context(), "")
	require.NoError(t, err)
	assert.Empty(t, stacks)
}

// The generated password reaches the stack alone: the deploy the runner is sent and the created event carry its name.
func TestCreateStackFromTemplate_GeneratesTheSecretAndDeploysWithNoRepository(t *testing.T) {
	store := openStore(t)
	svc := newService(t, store)
	stack, d, err := svc.CreateStackWithOptions(t.Context(), postgresStack(map[string]string{"POSTGRES_DB": "shop"}), nil, deploy.CreateStackOptions{Deploy: true})
	require.NoError(t, err)
	require.NotNil(t, d)

	password := stack.Env["POSTGRES_PASSWORD"]
	assert.GreaterOrEqual(t, len(password), 20)
	assert.Equal(t, map[string]string{"POSTGRES_USER": "app", "POSTGRES_DB": "shop", "POSTGRES_PASSWORD": password}, stack.Env)
	services, err := svc.ListServices(t.Context(), stack.ID)
	require.NoError(t, err)
	require.Len(t, services, 1)
	assert.Equal(t, "postgres", services[0].Name)
	assert.Equal(t, []string{"5432"}, services[0].Declared.Ports)

	ev := requested(t, store)
	assert.Equal(t, "deploy", ev.Kind)
	assert.Empty(t, ev.Repo)
	assert.Contains(t, ev.ComposeFile, "image: postgres:")
	pending, err := store.Outbox.Unpublished(t.Context(), 100)
	require.NoError(t, err)
	for _, e := range pending {
		assert.NotContains(t, string(e.Payload), password, e.Topic)
	}

	other, _, err := svc.CreateStackWithOptions(t.Context(), func() deploy.Stack { s := postgresStack(nil); s.Name = "Other DB"; return s }(), nil, deploy.CreateStackOptions{})
	require.NoError(t, err)
	assert.NotEqual(t, password, other.Env["POSTGRES_PASSWORD"])
}

func TestTemplateStack_DeploysOnlyItsComposeFileUntilARepositoryIsAttached(t *testing.T) {
	store := openStore(t)
	svc := newService(t, store)
	stack, first, err := svc.CreateStackWithOptions(t.Context(), postgresStack(nil), nil, deploy.CreateStackOptions{Deploy: true})
	require.NoError(t, err)
	_, err = svc.Deploy(t.Context(), deploy.DeployRequest{StackID: stack.ID, Image: "postgres:latest"})
	require.ErrorIs(t, err, apperrs.ErrInvalid)

	assert.NotContains(t, requested(t, store).ComposeFile, "HOST_PORT", "nothing is published until asked for")
	require.NoError(t, store.Deploys.UpdateStatus(t.Context(), first.ID, deploy.StatusFailed))

	// A page that was open before the template knows neither field, and its save keeps both.
	edited := *stack
	edited.Template, edited.ComposeFile = "", ""
	edited.Env["HOST_PORT"] = "15432"
	saved, err := svc.UpdateStack(t.Context(), edited)
	require.NoError(t, err)
	assert.Equal(t, "postgres", saved.Template)
	again, err := svc.Retry(t.Context(), first.ID, "user:web")
	require.NoError(t, err)
	assert.Contains(t, requested(t, store).ComposeFile, `"${HOST_PORT}:5432"`)
	require.NoError(t, store.Deploys.UpdateStatus(t.Context(), again.ID, deploy.StatusFailed))

	edited.BuildSource = &deploy.BuildSource{RepoOwner: "acme", RepoName: "db", ComposePath: "compose.yaml"}
	attached, err := svc.UpdateStack(t.Context(), edited)
	require.NoError(t, err)
	assert.Empty(t, attached.Template)
	_, err = svc.Deploy(t.Context(), deploy.DeployRequest{StackID: stack.ID})
	require.ErrorIs(t, err, apperrs.ErrInvalid, "it builds from its repository now")
}

// The runner looks for another stack's volumes until this one has come up on the machine it deploys to.
func TestTemplateStack_NamesItsVolumesUntilItHasComeUpOnItsMachine(t *testing.T) {
	store := openStore(t)
	svc := newService(t, store)
	stack, d, err := svc.CreateStackWithOptions(t.Context(), postgresStack(nil), nil, deploy.CreateStackOptions{Deploy: true})
	require.NoError(t, err)
	next := func(ended deploy.Status) deploy.DeployRequestedEvent {
		require.NoError(t, store.Deploys.UpdateStatus(t.Context(), d.ID, ended))
		d, err = svc.Deploy(t.Context(), deploy.DeployRequest{StackID: stack.ID})
		require.NoError(t, err)
		return requested(t, store)
	}
	first := requested(t, store)
	assert.Equal(t, []string{"shop-db_data"}, first.NewVolumes)
	assert.Equal(t, stack.ID, first.StackID)
	assert.Equal(t, []string{"shop-db_data"}, next(deploy.StatusFailed).NewVolumes, "a first deploy that failed proves nothing")
	assert.Empty(t, next(deploy.StatusHealthy).NewVolumes)

	moved := *stack
	moved.Machine = "prod-2"
	_, err = svc.UpdateStack(t.Context(), moved)
	require.NoError(t, err)
	assert.Equal(t, []string{"shop-db_data"}, next(deploy.StatusHealthy).NewVolumes, "another machine may hold another stack's")
}

// noReader is a machine whose runner reads no secrets manager, which stops a deploy before it starts.
type noReader struct{}

func (noReader) ManagersOn(context.Context, string) ([]string, error) { return nil, nil }

func TestHandler_CreateFromTemplate_SaysTheStackExistsWhenItsFirstDeployDoesNotStart(t *testing.T) {
	store := openStore(t)
	svc := newService(t, store)
	svc.SetSecretReaders(noReader{})
	post := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		deploy.NewHandler(svc).Routes().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/stacks", strings.NewReader(body)))
		return rec
	}
	rec := post(`{"project_id":"project-general","name":"shop-db","machine":"prod-1","template":"postgres","deploy":true,"env":{"POSTGRES_PASSWORD":"op://acme/shop-db/password"}}`)
	require.Equal(t, http.StatusCreated, rec.Code)
	var got struct {
		ID          string         `json:"id"`
		Deploy      *deploy.Deploy `json:"deploy"`
		DeployError string         `json:"deploy_error"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	assert.Nil(t, got.Deploy)
	assert.Contains(t, got.DeployError, "no runner on prod-1 can read 1Password references")
	_, err := svc.GetStack(t.Context(), got.ID)
	require.NoError(t, err)

	assert.Equal(t, http.StatusBadRequest, post(`{"project_id":"project-general","name":"x","machine":"prod-1","template":"oracle","deploy":true}`).Code, "nothing made is still an error")
}

var pinned = regexp.MustCompile(`:v?\d+\.\d+(\.\d+)?(-[a-z-]+)?$`)

// Each file must stand on its own: a pinned image, a health answer for the deploy to wait on where the image has none,
// its data in a volume, and every variable it reads offered in the form.
func TestServiceTemplates_AreTenPinnedAndAskForEveryVariableTheyRead(t *testing.T) {
	store := openStore(t)
	templates, err := newService(t, store).ServiceTemplates()
	require.NoError(t, err)
	require.Len(t, templates, 10)
	for _, tpl := range templates {
		t.Run(tpl.ID, func(t *testing.T) {
			assert.NotEmpty(t, tpl.Title)
			assert.NotEmpty(t, tpl.Description)
			assert.NotEmpty(t, tpl.Backup)
			assert.NotEmpty(t, tpl.FirstSteps)
			assert.Positive(t, tpl.Port)
			for _, image := range tpl.Images {
				assert.Regexp(t, pinned, image)
			}
			for port, compose := range map[string]string{"": composeOf(t, tpl, nil), "18080": composeOf(t, tpl, map[string]string{"HOST_PORT": "18080", "APP_NETWORK": "web_default"})} {
				var file struct {
					Services map[string]struct {
						Ports    []string       `yaml:"ports"`
						Networks map[string]any `yaml:"networks"`
					} `yaml:"services"`
				}
				require.NoError(t, yaml.Unmarshal([]byte(compose), &file))
				main, ok := file.Services[tpl.Service]
				require.True(t, ok, "the service it names is in the file")
				assert.Equal(t, port != "", len(main.Ports) == 1 && len(main.Networks) == 2)
				for _, read := range regexp.MustCompile(`\$\{([A-Z_]+)`).FindAllStringSubmatch(compose, -1) {
					known := read[1] == "COMPOSE_PROJECT_NAME"
					for _, v := range tpl.Variables {
						known = known || v.Name == read[1]
					}
					assert.True(t, known, "%s is read and never asked for", read[1])
				}
			}
		})
	}
}

// composeOf is the compose file a deploy of tpl sends with these values.
func composeOf(t *testing.T, tpl deploy.ServiceTemplate, env map[string]string) string {
	t.Helper()
	store := openStore(t)
	in := deploy.Stack{ProjectID: "project-general", Name: strings.ToLower(tpl.Title), Machine: "prod-1", Template: tpl.ID, Env: env}
	_, _, err := newService(t, store).CreateStackWithOptions(t.Context(), in, nil, deploy.CreateStackOptions{Deploy: true})
	require.NoError(t, err)
	return requested(t, store).ComposeFile
}
