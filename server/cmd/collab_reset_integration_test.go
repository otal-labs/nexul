package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/collab"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/opensocket/opensockettest"
)

func paragraphBody(text string) string {
	return `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"` + text + `"}]}]}`
}

func dialCollab(t *testing.T, srv *httptest.Server, docID, mode string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, srv.URL+"/ws/collab/"+docID+"?mode="+mode, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close(websocket.StatusNormalClosure, "") }) //nolint:errcheck // a close error says nothing about what the test checks
	return conn
}

func readCollab(t *testing.T, conn *websocket.Conn) collab.ServerMsg {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	_, data, err := conn.Read(ctx)
	require.NoError(t, err)
	var m collab.ServerMsg
	require.NoError(t, json.Unmarshal(data, &m))
	return m
}

func sendCollab(t *testing.T, conn *websocket.Conn, m collab.ClientMsg) {
	t.Helper()
	data, err := json.Marshal(m)
	require.NoError(t, err)
	require.NoError(t, conn.Write(t.Context(), websocket.MessageText, data))
}

// TestCollabReset_ServerWriteWinsOverLiveSession saves a doc through the use-case while an editor holds a live
// session: a commit the editor sent before hearing of the write must not overwrite it, and a later joiner must start
// from the written body rather than replay the session's older state.
func TestCollabReset_ServerWriteWinsOverLiveSession(t *testing.T) {
	t.Parallel()
	svc, store := newWired(t)
	seedMentionPeople(t, store)
	doc, err := svc.docsSvc.Create(as("u-oscar"), "project-general", "Plan", paragraphBody("first draft"))
	require.NoError(t, err)

	mux := http.NewServeMux()
	mux.Handle("GET /ws/collab/{id}", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		svc.collabHub.ServeHTTP(w, r.WithContext(identity.WithActor(r.Context(), identity.Actor{ID: "u-oscar"})))
	}))
	srv := httptest.NewServer(opensockettest.Hold(mux))
	t.Cleanup(srv.Close)

	editor := dialCollab(t, srv, doc.ID, "edit")
	readCollab(t, editor) // init
	viewer := dialCollab(t, srv, doc.ID, "view")
	readCollab(t, viewer) // init

	sendCollab(t, editor, collab.ClientMsg{Type: "hello", ClientID: 7})
	sendCollab(t, editor, collab.ClientMsg{Type: "update", Update: "dXBkYXRl"})
	relayed := readCollab(t, viewer)
	require.Equal(t, "update", relayed.Type)
	sendCollab(t, editor, collab.ClientMsg{Type: "commit", Update: "c25hcA==", BaseSeq: relayed.Seq, Body: paragraphBody("browser edit")})
	require.Equal(t, "commit", readCollab(t, viewer).Type)

	_, err = svc.docsSvc.Update(as("u-oscar"), doc.ID, "Plan", paragraphBody("agent rewrite"))
	require.NoError(t, err)

	sendCollab(t, editor, collab.ClientMsg{Type: "commit", Update: "c3RhbGU=", BaseSeq: relayed.Seq, Body: paragraphBody("stale browser edit")})
	// The editor's frames are handled in order, so its presence relay proves the stale commit was handled first.
	sendCollab(t, editor, collab.ClientMsg{Type: "presence", ClientID: 7, Payload: "cA=="})
	var seen []string
	for frame := readCollab(t, viewer); frame.Type != "presence"; frame = readCollab(t, viewer) {
		seen = append(seen, frame.Type)
	}
	assert.Equal(t, []string{"reset"}, seen, "the viewer hears the reset and never a relay of the stale commit")

	saved, err := svc.docsSvc.Get(as("u-oscar"), doc.ID)
	require.NoError(t, err)
	require.Contains(t, saved.Body, "agent rewrite")

	late := dialCollab(t, srv, doc.ID, "edit")
	init := readCollab(t, late)
	assert.Nil(t, init.Snapshot, "a joiner after the write must not replay the session's pre-write snapshot")
	assert.Empty(t, init.Updates)
	assert.Equal(t, "seed", readCollab(t, late).Type, "the first editor to join the cleared room seeds it from the body")

	sendCollab(t, late, collab.ClientMsg{Type: "update", Update: "c2VlZA=="})
	sendCollab(t, late, collab.ClientMsg{Type: "commit", Update: "bmV3", BaseSeq: init.Seq, Body: paragraphBody("edit after the write")})
	for readCollab(t, viewer).Type != "commit" {
	}
	saved, err = svc.docsSvc.Get(as("u-oscar"), doc.ID)
	require.NoError(t, err)
	assert.Contains(t, saved.Body, "edit after the write", "a commit based on the post-reset state still saves")
}

// TestCollabReset_SavesTheOpenSittingBeforeTheServerWrite files what an editor typed as its own version, below the
// version of the save that then replaces it, so the history reads in the order things happened.
func TestCollabReset_SavesTheOpenSittingBeforeTheServerWrite(t *testing.T) {
	t.Parallel()
	svc, store := newWired(t)
	seedMentionPeople(t, store)
	doc, err := svc.docsSvc.Create(as("u-oscar"), "project-general", "Plan", paragraphBody("first draft"))
	require.NoError(t, err)

	mux := http.NewServeMux()
	mux.Handle("GET /ws/collab/{id}", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		svc.collabHub.ServeHTTP(w, r.WithContext(identity.WithActor(r.Context(), identity.Actor{ID: "u-oscar"})))
	}))
	srv := httptest.NewServer(opensockettest.Hold(mux))
	t.Cleanup(srv.Close)

	editor := dialCollab(t, srv, doc.ID, "edit")
	readCollab(t, editor) // init
	viewer := dialCollab(t, srv, doc.ID, "view")
	readCollab(t, viewer) // init
	sendCollab(t, editor, collab.ClientMsg{Type: "update", Update: "dXBkYXRl"})
	relayed := readCollab(t, viewer)
	sendCollab(t, editor, collab.ClientMsg{Type: "commit", Update: "c25hcA==", BaseSeq: relayed.Seq, Body: paragraphBody("browser edit")})
	require.Equal(t, "commit", readCollab(t, viewer).Type)

	_, err = svc.docsSvc.Update(as("u-oscar"), doc.ID, "Plan", paragraphBody("agent rewrite"))
	require.NoError(t, err)

	hist, err := svc.docsSvc.History(as("u-oscar"), doc.ID)
	require.NoError(t, err)
	require.Len(t, hist.Versions, 3)
	assert.Equal(t, []string{"u-oscar"}, hist.Versions[1].EditorIDs)
	sitting, err := svc.docsSvc.GetVersion(as("u-oscar"), doc.ID, hist.Versions[1].Version)
	require.NoError(t, err)
	assert.Contains(t, sitting.Body, "browser edit", "the version below the save holds what the editor typed")
	save, err := svc.docsSvc.GetVersion(as("u-oscar"), doc.ID, hist.Versions[0].Version)
	require.NoError(t, err)
	assert.Contains(t, save.Body, "agent rewrite")
}

// TestCollabLeftover_WordsACrashLeftInTheRoomReachTheSavedText opens a doc whose room holds typing its last commit lacks,
// as the server finds it after a crash: a reader's opening changes nothing, and the first editor's saves the text for the
// people who typed it.
func TestCollabLeftover_WordsACrashLeftInTheRoomReachTheSavedText(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx := t.Context()
	doc, err := f.svc.docsSvc.Create(as(uWriter), "project-general", "Plan", paragraphBody("first draft"))
	require.NoError(t, err)
	_, err = f.store.Collab.AppendUpdate(ctx, doc.ID, uWriter, collab.KindSnapshot, "c25hcA==", 0)
	require.NoError(t, err)
	_, err = f.store.Collab.AppendUpdate(ctx, doc.ID, uOwner, collab.KindUpdate, "dHlwZWQ=", 0)
	require.NoError(t, err)

	mux := http.NewServeMux()
	mux.Handle("GET /ws/collab/{id}", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.svc.collabHub.ServeHTTP(w, r.WithContext(identity.WithActor(r.Context(), identity.Actor{ID: r.URL.Query().Get("as")})))
	}))
	srv := httptest.NewServer(opensockettest.Hold(mux))
	t.Cleanup(srv.Close)

	reader := dialCollab(t, srv, doc.ID, "view&as="+uReader)
	init := readCollab(t, reader)
	require.Len(t, init.Updates, 1)
	leftover := collab.ClientMsg{Type: "commit", Leftover: true, Update: "bWVyZ2Vk", BaseSeq: init.Seq, Body: paragraphBody("typed before the crash")}
	sendCollab(t, reader, leftover)
	writer := dialCollab(t, srv, doc.ID, "edit&as="+uWriter)
	readCollab(t, writer) // init
	saved, err := f.svc.docsSvc.Get(as(uReader), doc.ID)
	require.NoError(t, err)
	assert.Contains(t, saved.Body, "first draft")

	sendCollab(t, writer, leftover)
	require.Equal(t, "commit", readCollab(t, writer).Type)

	saved, err = f.svc.docsSvc.Get(as(uReader), doc.ID)
	require.NoError(t, err)
	assert.Contains(t, saved.Body, "typed before the crash")
	hist, err := f.svc.docsSvc.History(as(uWriter), doc.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{uOwner}, hist.Versions[0].EditorIDs, "neither opener is credited")
}
