package newservice

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

func TestAnswers_RefusesWhatWouldReachAnotherAddressOrNothing(t *testing.T) {
	good := Answers{Template: "acme/starter", Owner: "acme", Name: "orders", Machine: "m1"}
	_, err := good.clean()
	require.NoError(t, err)
	for name, change := range map[string]func(*Answers){
		"a template with no owner":     func(a *Answers) { a.Template = "starter" },
		"a template with a third part": func(a *Answers) { a.Template = "acme/starter/generate" },
		"an owner that climbs":         func(a *Answers) { a.Owner = ".." },
		"no owner":                     func(a *Answers) { a.Owner = " " },
		"a name with a path":           func(a *Answers) { a.Name = "orders/../shop" },
		"a name with a space":          func(a *Answers) { a.Name = "my orders" },
		"no machine":                   func(a *Answers) { a.Machine = "" },
		"a port past the last":         func(a *Answers) { a.Port = 70000 },
	} {
		a := good
		change(&a)
		_, err := a.clean()
		require.ErrorIs(t, err, apperrs.ErrInvalid, name)
	}
}

// TestAnswers_RouteGoesToAPortTheFileNames: a hostname sent nowhere, or to a service that isn't there, is refused before
// anything is made.
func TestAnswers_RouteGoesToAPortTheFileNames(t *testing.T) {
	compose := Candidate{Kind: "compose", Path: "compose.yml", Services: []CandidateService{{Name: "worker"}, {Name: "web", Ports: []int{3000, 9000}}}}
	docker := Candidate{Kind: "dockerfile", Path: "Dockerfile", Services: []CandidateService{{Name: "x", Ports: []int{8080}}}}
	silent := Candidate{Kind: "compose", Path: "compose.yml", Services: []CandidateService{{Name: "web"}}}
	for name, tt := range map[string]struct {
		c       Candidate
		ask     Answers
		service string
		port    int
		refused bool
	}{
		"the first service with a port": {compose, Answers{}, "web", 3000, false},
		"a port that was given":         {compose, Answers{Port: 9000}, "web", 9000, false},
		"a service with no port":        {compose, Answers{Service: "worker"}, "", 0, true},
		"a service that isn't there":    {compose, Answers{Service: "api", Port: 80}, "", 0, true},
		"a Dockerfile's one container":  {docker, Answers{Service: "x"}, "", 8080, false},
		"one service, its port given":   {silent, Answers{Port: 80}, "web", 80, false},
		"one service, no port anywhere": {silent, Answers{}, "", 0, true},
	} {
		a := tt.ask
		a.Hostname = "orders.example.com"
		err := a.route(tt.c)
		if tt.refused {
			require.ErrorIs(t, err, apperrs.ErrInvalid, name)
			continue
		}
		require.NoError(t, err, name)
		assert.Equal(t, tt.service, a.Service, name)
		assert.Equal(t, tt.port, a.Port, name)
	}
	none := Answers{Service: "web", Port: 80}
	require.NoError(t, none.route(compose))
	assert.Empty(t, none.Service, "without a hostname nothing is routed")
}
