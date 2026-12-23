package gitea

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/otal-labs/nexul/internal/gitprovider"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// busyRecorder is a database that is busy for longer than the host waits.
type busyRecorder struct {
	*recorder
	giveUp func()
}

func (b busyRecorder) Record(ctx context.Context, receipt string, ev eventbus.OutboxEvent) error {
	b.giveUp()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return b.recorder.Record(ctx, receipt, ev)
}

func TestReceiver_TheHostStopsWaiting_TheDeliveryIsKept(t *testing.T) {
	t.Parallel()
	src := HookSource{WorkspaceID: "w-1", Host: "git.example.com", RepoID: 7, Version: "v1"}
	kept := &recorder{seen: map[string]bool{}, events: map[string]any{}}
	ctx, giveUp := context.WithCancel(t.Context())
	mux := http.NewServeMux()
	mux.Handle("POST "+HookPath, NewReceiver(perRepo, busyRecorder{kept, giveUp}, &attachments{stored: map[HookSource]Attachment{src: {Owner: "acme@git.example.com", Name: "widgets"}}}))
	waiting := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { mux.ServeHTTP(w, r.WithContext(ctx)) })

	code := deliver(waiting, src.Path(), perRepo(src), "push", "d1", []byte(`{"ref":"refs/heads/main","repository":{"id":7}}`))
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, []string{gitprovider.TopicProviderEvent}, kept.topics)
}
