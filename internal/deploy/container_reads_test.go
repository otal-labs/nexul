package deploy

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stacksWithContainers stores n stacks of proj-1 on machine, each with one container routed at host-i.example.com.
func stacksWithContainers(t *testing.T, n int, machine string) (*fakeStackRepo, *fakeContainerRepo, []RequestRoute) {
	t.Helper()
	stacks, containers := newFakeStackRepo(), newFakeContainerRepo()
	routes := make([]RequestRoute, 0, n)
	for i := range n {
		st := validStack()
		st.ID, st.Slug, st.Machine = fmt.Sprintf("s-%d", i), fmt.Sprintf("app-%d", i), machine
		require.NoError(t, stacks.Create(t.Context(), &st))
		c := &Container{ID: fmt.Sprintf("c-%d", i), StackID: st.ID, Name: "web", ContainerName: fmt.Sprintf("app-%d-web-1", i)}
		require.NoError(t, containers.Create(t.Context(), c))
		routes = append(routes, RequestRoute{Hostname: fmt.Sprintf("Host-%d.example.com", i), ContainerID: c.ID})
	}
	return stacks, containers, routes
}

// TestRoutedHostnames_ReadsEveryStacksContainersOnce: a check round reads the containers of all its stacks in one
// listing, whatever the number of stacks, and still maps each stack to only its own hostnames.
func TestRoutedHostnames_ReadsEveryStacksContainersOnce(t *testing.T) {
	for _, n := range []int{2, 12} {
		t.Run(fmt.Sprintf("%d stacks", n), func(t *testing.T) {
			stacks, containers, routes := stacksWithContainers(t, n, "prod")
			s := newTestServiceWith(newFakeRepo(), stacks, containers, newFakeProjects())
			s.SetRequestCounts(&fakeRequestSources{routes: routes}, newFakeRequestRepo())
			due := []*Check{{StackID: "s-0", Kind: CheckHTTP}, {StackID: "s-0", Kind: CheckHTTP}, {StackID: "s-1", Kind: CheckHeartbeat}}
			for i := 1; i < n; i++ {
				due = append(due, &Check{StackID: fmt.Sprintf("s-%d", i), Kind: CheckHTTP})
			}
			containers.reads = 0

			got, err := s.routedHostnames(t.Context(), due)
			require.NoError(t, err)
			assert.Equal(t, 1, containers.reads)
			require.Len(t, got, n)
			for i := range n {
				assert.Equal(t, map[string]bool{fmt.Sprintf("host-%d.example.com", i): true}, got[fmt.Sprintf("s-%d", i)])
			}
		})
	}
}

func TestRoutedHostnames_AnUnreadableListingFailsTheRound(t *testing.T) {
	stacks, containers, routes := stacksWithContainers(t, 2, "prod")
	s := newTestServiceWith(newFakeRepo(), stacks, containers, newFakeProjects())
	s.services = failingRows{containers}
	s.SetRequestCounts(&fakeRequestSources{routes: routes}, newFakeRequestRepo())
	_, err := s.routedHostnames(t.Context(), []*Check{{StackID: "s-0", Kind: CheckHTTP}})
	assert.ErrorContains(t, err, "rows unreadable")
}

// TestContainerTargets_ReadsTheMachinesStacksOnce: adopting a gateway reads the containers of every stack the project
// has on the machine in one listing, and leaves out the stacks on other machines.
func TestContainerTargets_ReadsTheMachinesStacksOnce(t *testing.T) {
	for _, n := range []int{2, 12} {
		t.Run(fmt.Sprintf("%d stacks", n), func(t *testing.T) {
			stacks, containers, _ := stacksWithContainers(t, n, "prod")
			elsewhere := validStack()
			elsewhere.ID, elsewhere.Slug, elsewhere.Machine = "s-elsewhere", "elsewhere", "staging"
			require.NoError(t, stacks.Create(t.Context(), &elsewhere))
			require.NoError(t, containers.Create(t.Context(), &Container{ID: "c-elsewhere", StackID: elsewhere.ID, Name: "db", ContainerName: "elsewhere-db-1"}))
			s := newTestServiceWith(newFakeRepo(), stacks, containers, newFakeProjects())
			containers.reads = 0

			got, err := s.containerTargets(t.Context(), "proj-1", "prod")
			require.NoError(t, err)
			assert.Equal(t, 1, containers.reads)
			assert.Len(t, got, n+1, "every runtime name, plus the service name the stacks share")
			assert.Equal(t, fmt.Sprintf("c-%d", n-1), got[fmt.Sprintf("app-%d-web-1", n-1)])
			assert.NotContains(t, got, "elsewhere-db-1")
		})
	}
}

func TestContainerTargets_AnUnreadableListingFails(t *testing.T) {
	stacks, containers, _ := stacksWithContainers(t, 2, "prod")
	s := newTestServiceWith(newFakeRepo(), stacks, containers, newFakeProjects())
	s.services = failingRows{containers}
	_, err := s.containerTargets(t.Context(), "proj-1", "prod")
	assert.ErrorContains(t, err, "rows unreadable")
}
