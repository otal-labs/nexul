package integrations_test

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/integrations"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

type gate bool

func (g gate) HoldsAnywhere(context.Context, string, permissions.Action) (bool, error) {
	return bool(g), nil
}

func chainedStore(t *testing.T, rows int) (*integrations.Service, *sql.DB) {
	t.Helper()
	db := migrated.DB(t)
	s := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	for i := range rows {
		require.NoError(t, s.Audit.Append(t.Context(), integrations.AuditEntry{
			ID: fmt.Sprintf("a-%04d", i+1), ActorType: "user", ActorID: "u-alice", TokenID: "tok-1", Action: "PATCH /api/tickets/t1",
			CreatedAt: time.Unix(int64(1000+i), 0), Via: "token",
		}))
	}
	return integrations.NewService(integrations.Config{Audit: s.Audit, Perms: gate(true), Now: time.Now}), db
}

// TestChainHash_Version1IsPinned: the encoding of an old row never changes, NULL and "" hash apart, and a version
// this build does not know is refused rather than guessed.
func TestChainHash_Version1IsPinned(t *testing.T) {
	via := "session"
	row := integrations.ChainRow{Seq: 1, Version: 1, ID: "a-1", ActorType: "user", ActorID: "u-alice", Action: "PATCH /api/tickets/t1", CreatedAt: 1000, Via: &via}

	got, err := integrations.ChainHash(integrations.AuditChainGenesis, row)
	require.NoError(t, err)
	assert.Equal(t, "8f6408b4957b5e3c48da30cd5d7ceb0ef704c2b15fe647c82ba4c0c4fe51e29d", got)

	empty := ""
	row.TokenID = &empty
	withEmpty, err := integrations.ChainHash(integrations.AuditChainGenesis, row)
	require.NoError(t, err)
	assert.NotEqual(t, got, withEmpty, "an empty token id is not a NULL one")

	row.Version = 2
	_, err = integrations.ChainHash(integrations.AuditChainGenesis, row)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
}

// TestAuditChainRoutes_WithoutReadAuditLogRefuseBeforeAnyZipByte: a refused export is an error answer, not a broken
// download, and with the permission the proof comes down as a zip.
func TestAuditChainRoutes_WithoutReadAuditLogRefuseBeforeAnyZipByte(t *testing.T) {
	db := migrated.DB(t)
	s := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	get := func(allowed bool, path string) *httptest.ResponseRecorder {
		svc := integrations.NewService(integrations.Config{Audit: s.Audit, Perms: gate(allowed), Now: time.Now})
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req = req.WithContext(identity.WithActor(req.Context(), identity.Actor{ID: "u-bob"}))
		rec := httptest.NewRecorder()
		integrations.NewHandler(svc).Routes().ServeHTTP(rec, req)
		return rec
	}

	for _, path := range []string{"/api/audit/proof", "/api/audit/verify"} {
		rec := get(false, path)
		assert.Equal(t, http.StatusForbidden, rec.Code, path)
		assert.NotEqual(t, "application/zip", rec.Header().Get("Content-Type"), path)
	}

	rec := get(true, "/api/audit/proof")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, `attachment; filename="audit-proof.zip"`, rec.Header().Get("Content-Disposition"))
	unzip(t, rec.Body.Bytes())
	rec = get(true, "/api/audit/verify?after=-3")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"intact":true,"checked":0,"unchained":0}`, rec.Body.String(), "a negative after starts from the beginning")
}

// TestVerifyAuditChain_NamesTheFirstRowThatDoesNotFollow: an edited row and a removed row are each named by the
// first row whose hash no longer follows.
func TestVerifyAuditChain_NamesTheFirstRowThatDoesNotFollow(t *testing.T) {
	cases := []struct {
		name, tamper string
		want         integrations.ChainBreak
	}{
		{"an edited action", `UPDATE audit_log SET action = 'GET /api/tickets' WHERE id = 'a-0003'`, integrations.ChainBreak{Seq: 3, ID: "a-0003", Reason: "changed"}},
		{"an edited time", `UPDATE audit_log SET created_at = created_at + 1 WHERE id = 'a-0002'`, integrations.ChainBreak{Seq: 2, ID: "a-0002", Reason: "changed"}},
		{"a removed row", `DELETE FROM audit_log WHERE id = 'a-0004'`, integrations.ChainBreak{Seq: 5, ID: "a-0005", Reason: "missing"}},
		{"a row rehashed alone", `UPDATE audit_log SET action = 'x', chain_hash = (SELECT chain_hash FROM audit_log WHERE id = 'a-0001') WHERE id = 'a-0003'`, integrations.ChainBreak{Seq: 3, ID: "a-0003", Reason: "changed"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, db := chainedStore(t, 5)
			_, err := db.Exec(tc.tamper)
			require.NoError(t, err)

			rep, err := svc.VerifyAuditChain(t.Context(), "u-alice", 0)
			require.NoError(t, err)

			assert.False(t, rep.Intact)
			assert.Equal(t, &tc.want, rep.Break)
		})
	}
}

// TestVerifyAuditChain_WalksALongChainInBoundedResumablePages: one call checks at most a page and says where to go
// on; the next call picks up there and reaches the head.
func TestVerifyAuditChain_WalksALongChainInBoundedResumablePages(t *testing.T) {
	svc, _ := chainedStore(t, 1002)

	first, err := svc.VerifyAuditChain(t.Context(), "u-alice", 0)
	require.NoError(t, err)
	require.True(t, first.Intact)
	assert.Equal(t, 1000, first.Checked)
	assert.Equal(t, int64(1000), first.Next)
	assert.Equal(t, int64(0), *first.Unchained)

	rest, err := svc.VerifyAuditChain(t.Context(), "u-alice", first.Next)
	require.NoError(t, err)
	assert.True(t, rest.Intact)
	assert.Equal(t, 2, rest.Checked)
	assert.Zero(t, rest.Next, "the walk reached the head")
	assert.Equal(t, int64(1002), rest.Head.Seq)

	gone, err := svc.VerifyAuditChain(t.Context(), "u-alice", 5000)
	require.NoError(t, err)
	assert.Equal(t, &integrations.ChainBreak{Seq: 5000, Reason: "missing"}, gone.Break, "resuming at a row that is not there is a break")
}

// TestExportAuditProof_TheOfflineVerifierChecksTheChain runs the exported verify.py: it passes the export as written,
// names the row when one is edited, and catches rows removed from the end against a head copied out earlier.
func TestExportAuditProof_TheOfflineVerifierChecksTheChain(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is not installed")
	}
	svc, _ := chainedStore(t, 4)
	write, err := svc.ExportAuditProof(t.Context(), "u-alice")
	require.NoError(t, err)
	var buf bytes.Buffer
	require.NoError(t, write(&buf))
	dir := unzip(t, buf.Bytes())
	run := func(args ...string) (string, error) {
		out, err := exec.Command(python, append([]string{filepath.Join(dir, "verify.py"), filepath.Join(dir, "audit-chain.jsonl")}, args...)...).CombinedOutput()
		return string(out), err
	}
	head, err := svc.VerifyAuditChain(t.Context(), "u-alice", 0)
	require.NoError(t, err)

	out, err := run("--expect", fmt.Sprintf("%d:%s", head.Head.Seq, head.Head.Hash))
	require.NoError(t, err, out)
	assert.Contains(t, out, "OK: 4 rows")

	out, err = run("--expect", "6:"+head.Head.Hash)
	require.Error(t, err)
	assert.Contains(t, out, "rows were removed from its end")

	path := filepath.Join(dir, "audit-chain.jsonl")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, bytes.Replace(data, []byte(`"actor_id":"u-alice"`), []byte(`"actor_id":"u-mallory"`), 1), 0o600))
	out, err = run()
	require.Error(t, err)
	assert.Contains(t, out, "row a-0001 (seq 1)")
}

func unzip(t *testing.T, data []byte) string {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	dir := t.TempDir()
	var names []string
	for _, f := range r.File {
		names = append(names, f.Name)
		rc, err := f.Open()
		require.NoError(t, err)
		b, err := io.ReadAll(rc)
		require.NoError(t, err)
		require.NoError(t, rc.Close())
		require.NoError(t, os.WriteFile(filepath.Join(dir, f.Name), b, 0o600))
	}
	assert.Equal(t, "audit-chain.jsonl verify.py", strings.Join(names, " "))
	return dir
}
