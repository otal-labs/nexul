package topology

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// besideRepo has a second change go on once the first has read the canvas called on, until it is done or waits for the first.
type besideRepo struct {
	*fakeRepo
	on     string
	second func()
}

func (r *besideRepo) Get(ctx context.Context, key string) (*Canvas, error) {
	c, err := r.fakeRepo.Get(ctx, key)
	second := r.second
	if second == nil || key != r.on {
		return c, err
	}
	r.second = nil
	done := make(chan struct{})
	go func() { defer close(done); second() }()
	select {
	case <-done:
	case <-time.After(200 * time.Millisecond):
	}
	return c, err
}

func container(id string) Node {
	return Node{ID: id, Data: NodeData{Name: id, Runtime: "docker", Status: ServiceHealthy}}
}

// Every stack's containers are on one canvas, and a stack made, deployed or deleted reaches it on its own.
func TestServiceNodes_TwoChangesAtOnce_BothStay(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		second func(*Service) error
		want   []string
	}{
		"another stack is made":    {func(s *Service) error { _, err := s.AddServiceNode(t.Context(), container("web")); return err }, []string{"api", "web", "worker"}},
		"another stack is deleted": {func(s *Service) error { _, err := s.RemoveServiceNode(t.Context(), "api"); return err }, []string{"worker"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo := &besideRepo{fakeRepo: newFakeRepo(), on: registryKey}
			s := NewService(repo)
			_, err := s.AddServiceNode(t.Context(), container("api"))
			require.NoError(t, err)
			second := make(chan error, 1)
			repo.second = func() { second <- tt.second(s) }

			_, err = s.SyncServiceNodes(t.Context(), []Node{container("worker")}, nil)
			require.NoError(t, err)
			require.NoError(t, <-second)

			c, err := s.load(t.Context(), registryKey)
			require.NoError(t, err)
			got := []string{}
			for _, n := range c.Nodes {
				got = append(got, n.ID)
			}
			assert.ElementsMatch(t, tt.want, got)
		})
	}
}

func TestCanvas_TwoPeopleDrawAtOnce_BothStay(t *testing.T) {
	t.Parallel()
	repo := &besideRepo{fakeRepo: newFakeRepo(), on: "w-1"}
	s := NewService(repo)
	draw := func(id string) error {
		_, err := s.AddNode(t.Context(), "w-1", Node{ID: id, Type: NodeExternal, Data: NodeData{Name: id, Label: LabelDomain}})
		return err
	}
	second := make(chan error, 1)
	repo.second = func() { second <- draw("mail") }
	require.NoError(t, draw("payments"))
	require.NoError(t, <-second)
	c, err := s.Get(t.Context(), "w-1")
	require.NoError(t, err)
	assert.Len(t, c.Nodes, 2)
}
