package deploy_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus/outbox"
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

// The runner replaces no container it can't tell for the stack's, so the server claims what it has had up on the machine, or
// imported there, and nothing on a machine the stack only moved to.
func TestStack_ClaimsItsContainersOnlyWhereItHasThem(t *testing.T) {
	store := openStore(t)
	svc := newService(t, store)
	stack, err := svc.CreateStack(t.Context(), deploy.Stack{ProjectID: "project-general", Machine: "prod-1", Name: "web", Strategy: deploy.StrategyRun, DockerNetwork: "web"}, nil)
	require.NoError(t, err)
	d, err := svc.Deploy(t.Context(), deploy.DeployRequest{StackID: stack.ID, Image: "web:1"})
	require.NoError(t, err)
	next := func(ended deploy.Status) []string {
		require.NoError(t, store.Deploys.UpdateStatus(t.Context(), d.ID, ended))
		d, err = svc.Deploy(t.Context(), deploy.DeployRequest{StackID: stack.ID, Image: "web:1"})
		require.NoError(t, err)
		return requested(t, store).OwnContainers
	}
	moveTo := func(machine string) {
		moved := *stack
		moved.Machine = machine
		_, err := svc.UpdateStack(t.Context(), moved)
		require.NoError(t, err)
	}
	assert.Equal(t, []string{}, requested(t, store).OwnContainers, "nil would be a server that does not say")
	assert.Equal(t, []string{}, next(deploy.StatusFailed), "a first deploy that failed may have failed on a stranger's")
	require.NoError(t, store.Deploys.AppendLogLines(t.Context(), d.ID, []deploy.LogLine{{Phase: "deploy", Text: "docker run --name web web:1"}}))
	assert.Equal(t, []string{"web"}, next(deploy.StatusFailed), "one that failed with its container up left that container")
	moveTo("prod-2")
	assert.Equal(t, []string{}, next(deploy.StatusFailed), "a container of that name there is somebody else's")
	moveTo("prod-1")
	assert.Equal(t, []string{"web"}, next(deploy.StatusFailed), "back where it left its own")

	require.NoError(t, store.Deploys.UpdateStatus(t.Context(), d.ID, deploy.StatusFailed))
	require.NoError(t, svc.DeleteStack(t.Context(), stack.ID))
	assert.Equal(t, []string{"web"}, deletedClaims(t, store), "its teardown takes no more than that")

	imported, err := svc.CreateStack(t.Context(), deploy.Stack{ProjectID: "project-general", Machine: "prod-1", Name: "shop", Strategy: deploy.StrategyCompose}, nil)
	require.NoError(t, err)
	require.NoError(t, store.Services.Upsert(t.Context(), &deploy.Container{ID: "c-found", StackID: imported.ID, Name: "db", ContainerName: "shop_db", ObservedAt: time.Now()}))
	d, err = svc.Deploy(t.Context(), deploy.DeployRequest{StackID: imported.ID, Image: "shop:1"})
	require.NoError(t, err)
	defer func() {
		require.NoError(t, store.Deploys.UpdateStatus(t.Context(), d.ID, deploy.StatusFailed))
		require.NoError(t, svc.DeleteStack(t.Context(), imported.ID))
		assert.Equal(t, []string{"shop", "shop_db"}, deletedClaims(t, store), "and goes with it")
	}()
	assert.Equal(t, []string{"shop", "shop_db"}, requested(t, store).OwnContainers, "what an import found is the stack's from then on, and so is its project")
}

// Compose tells projects apart by name alone, so claiming the name of one the stack was never in would take that one down.
func TestDeleteStack_ClaimsAComposeProjectOnlyByAContainerOfIt(t *testing.T) {
	for container, want := range map[string][]string{"shop-db-1": {"shop", "shop-db-1"}, "shop_db_1": {"shop", "shop_db_1"}, "postgres": {"postgres"}, "shopping-db-1": {"shopping-db-1"}} {
		t.Run(container, func(t *testing.T) {
			store := openStore(t)
			svc := newService(t, store)
			stack, err := svc.CreateStack(t.Context(), deploy.Stack{ProjectID: "project-general", Machine: "prod-1", Name: "shop", Strategy: deploy.StrategyCompose}, nil)
			require.NoError(t, err)
			require.NoError(t, store.Services.Upsert(t.Context(), &deploy.Container{ID: "c-found", StackID: stack.ID, Name: "db", ContainerName: container, ObservedAt: time.Now()}))
			require.NoError(t, svc.DeleteStack(t.Context(), stack.ID))
			assert.Equal(t, want, deletedClaims(t, store))
		})
	}
}

// sharedDocker is a runner side that stops nothing and knows which machines are one Docker.
type sharedDocker map[string]string

func (sharedDocker) StopLeft(context.Context, string, string, string, string, time.Duration) (string, error) {
	return "", nil
}

func (d sharedDocker) MayShareDocker(_ context.Context, a, b string) bool {
	return d[a] == "" || d[b] == "" || d[a] == d[b]
}

// enrolled are the machines there are and when each was first seen.
type enrolled map[string]time.Time

func (e enrolled) MachineName(context.Context, string) (string, error) {
	return "", apperrs.ErrNotFound
}

func (e enrolled) Machines(context.Context) ([]deploy.MachineRef, error) { return nil, nil }

func (e enrolled) Named(_ context.Context, name string) (bool, error) {
	_, ok := e[name]
	return ok, nil
}

func (e enrolled) FirstSeen(_ context.Context, name string) (time.Time, error) { return e[name], nil }

// A host enrolled again under another name still runs what the stack started there, from a runner that set no label: refused as a
// stranger's, the next deploy would fail where the last one worked. A stack moved to a host that was there all along has nothing
// there, and a delete claims nothing in doubt, since what it removes by mistake is gone.
func TestStack_ClaimsItsContainersOnAMachineThatMayBeTheOneItWasOn(t *testing.T) {
	before, since := time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	for name, tt := range map[string]struct {
		machines enrolled
		dockers  sharedDocker
		renamed  bool // the machine got another name before deploys and stacks noted it as a move
		deployed bool // the next deploy claims its container on prod-2
	}{
		"removed, and enrolled again since":                 {machines: enrolled{"prod-2": since}, deployed: true},
		"removed, and moved to one that was there before":   {machines: enrolled{"prod-2": before}},
		"renamed before deploys followed one":               {machines: enrolled{"prod-2": before}, renamed: true, deployed: true},
		"still there, with no runner to ask":                {machines: enrolled{"prod-1": before, "prod-2": since}, dockers: sharedDocker{"prod-2": "b"}, deployed: true},
		"still there, two runners on one Docker":            {machines: enrolled{"prod-1": before, "prod-2": since}, dockers: sharedDocker{"prod-1": "a", "prod-2": "a"}, deployed: true},
		"still there, on another Docker than the new one's": {machines: enrolled{"prod-1": before, "prod-2": since}, dockers: sharedDocker{"prod-1": "a", "prod-2": "b"}},
	} {
		for _, imported := range []bool{false, true} {
			if imported && tt.renamed {
				continue // an import notes the machine it found the containers on only as the stack moves
			}
			t.Run(fmt.Sprintf("%s, imported %t", name, imported), func(t *testing.T) {
				store := openStore(t)
				svc := newService(t, store)
				svc.SetMachineLookup(tt.machines)
				svc.SetLeftCopies(store.LeftCopies, tt.dockers, nil)
				stack, err := svc.CreateStack(t.Context(), deploy.Stack{ProjectID: "project-general", Machine: "prod-1", Name: "web", Strategy: deploy.StrategyRun, DockerNetwork: "web"}, nil)
				require.NoError(t, err)
				if !imported {
					d, err := svc.Deploy(t.Context(), deploy.DeployRequest{StackID: stack.ID, Image: "web:1"})
					require.NoError(t, err)
					require.NoError(t, store.Deploys.UpdateStatus(t.Context(), d.ID, deploy.StatusHealthy))
				}
				seen := &deploy.Container{ID: "c-web", StackID: stack.ID, Name: "web", ContainerName: "web", ObservedAt: time.Now()}
				if !tt.renamed {
					require.NoError(t, store.Services.Upsert(t.Context(), seen))
				}
				moved := *stack
				moved.Machine = "prod-2"
				_, err = svc.UpdateStack(t.Context(), moved)
				require.NoError(t, err)
				if tt.renamed {
					require.NoError(t, store.Services.Upsert(t.Context(), seen))
				}

				want := []string{}
				if tt.deployed {
					want = []string{"web"}
				}
				d, err := svc.Deploy(t.Context(), deploy.DeployRequest{StackID: stack.ID, Image: "web:1"})
				require.NoError(t, err)
				assert.Equal(t, want, requested(t, store).OwnContainers)
				require.NoError(t, store.Deploys.UpdateStatus(t.Context(), d.ID, deploy.StatusFailed))

				require.NoError(t, svc.DeleteStack(t.Context(), stack.ID))
				assert.Equal(t, []string{}, deletedClaims(t, store), "no deploy and no import was on prod-2")
			})
		}
	}
}

// A name can go to another host once its machine is removed, and what is on record is of the first.
func TestDeleteStack_ClaimsNothingOnANewMachineOfAnOldName(t *testing.T) {
	for name, tt := range map[string]struct {
		seen time.Time
		want []string
	}{
		"the machine it was deployed to": {time.Now().Add(-time.Hour), []string{"web"}},
		"enrolled since":                 {time.Now().Add(time.Hour), []string{}},
	} {
		for _, imported := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, imported %t", name, imported), func(t *testing.T) {
				store := openStore(t)
				svc := newService(t, store)
				svc.SetMachineLookup(enrolled{"prod-1": tt.seen})
				stack, err := svc.CreateStack(t.Context(), deploy.Stack{ProjectID: "project-general", Machine: "prod-1", Name: "web", Strategy: deploy.StrategyRun, DockerNetwork: "web"}, nil)
				require.NoError(t, err)
				if imported {
					require.NoError(t, store.Services.Upsert(t.Context(), &deploy.Container{ID: "c-web", StackID: stack.ID, Name: "web", ContainerName: "web", ObservedAt: time.Now()}))
				}
				if !imported {
					d, err := svc.Deploy(t.Context(), deploy.DeployRequest{StackID: stack.ID, Image: "web:1"})
					require.NoError(t, err)
					require.NoError(t, store.Deploys.UpdateStatus(t.Context(), d.ID, deploy.StatusHealthy))
				}
				require.NoError(t, svc.DeleteStack(t.Context(), stack.ID))
				assert.Equal(t, tt.want, deletedClaims(t, store))
			})
		}
	}
}

func deletedClaims(t *testing.T, store *storage.Store) []string {
	t.Helper()
	pending, err := store.Outbox.Unpublished(t.Context(), 100)
	require.NoError(t, err)
	slices.Reverse(pending)
	i := slices.IndexFunc(pending, func(e outbox.Entry) bool { return e.Topic == deploy.TopicStackDeleted })
	require.GreaterOrEqual(t, i, 0)
	var deleted deploy.StackDeletedEvent
	require.NoError(t, json.Unmarshal(pending[i].Payload, &deleted))
	return deleted.OwnContainers
}
