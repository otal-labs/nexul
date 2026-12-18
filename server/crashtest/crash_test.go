//go:build linux

// Package crashtest SIGKILLs the real server mid-write and mid-upgrade, restarts it and checks ADR 0325's promise.
package crashtest

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	mrand "math/rand/v2"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

// enabled reads NEXUL_CRASH=1, NEXUL_CRASH_CYCLES (3, what a sentinel run affords), NEXUL_CRASH_DB and NEXUL_CRASH_UPGRADE_DB.
func enabled(t *testing.T) int {
	if os.Getenv("NEXUL_CRASH") != "1" {
		t.Skip("NEXUL_CRASH=1 runs the crash harness")
	}
	n, err := strconv.Atoi(cmpOr(os.Getenv("NEXUL_CRASH_CYCLES"), "3"))
	require.NoError(t, err)
	return n
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

var buildOnce = sync.OnceValues(func() (string, error) {
	dir, err := os.MkdirTemp("", "nexul-crash-bin-")
	if err != nil {
		return "", err
	}
	bin := filepath.Join(dir, "nexul-server")
	out, err := exec.Command("go", "build", "-o", bin, "github.com/otal-labs/nexul/server/cmd").CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("build server: %w: %s", err, out)
	}
	return bin, nil
})

func TestCrash_KillWhileTwentyClientsWrite(t *testing.T) {
	cycles := enabled(t)
	bin, err := buildOnce()
	require.NoError(t, err)
	seed := os.Getenv("NEXUL_CRASH_DB")
	if seed == "" {
		seed = filepath.Join(t.TempDir(), "seed.db")
		freshSeed(t, seed)
	}
	for i := range cycles {
		t.Run(fmt.Sprintf("cycle-%03d", i), func(t *testing.T) { killCycle(t, bin, seed) })
	}
}

// freshSeed is the migrated image with an owner who can sign in, as onboarding leaves a new instance.
func freshSeed(t *testing.T, path string) {
	migrated.Copy(t, path)
	db, err := storage.OpenDB(path)
	require.NoError(t, err)
	defer func() { require.NoError(t, db.Close()) }()
	_, err = db.Exec(`
INSERT INTO users (id, login, name, first_login_done, account_status, created_at, updated_at) VALUES ('u-alice', 'alice', 'Alice', 1, 'active', 1, 1);
INSERT INTO workspace_members (user_id, workspace_id, created_at) VALUES ('u-alice', 'workspace-default', 1);
INSERT INTO roles (id, workspace_id, name, is_owner_role, created_at, updated_at) VALUES ('role-owner', 'workspace-default', 'Owner', 1, 1, 1);
INSERT INTO member_roles (user_id, workspace_id, role_id, created_at) VALUES ('u-alice', 'workspace-default', 'role-owner', 1);
PRAGMA wal_checkpoint(TRUNCATE);`)
	require.NoError(t, err)
}

// signIn adds a session for the instance's first person and returns its bearer token.
func signIn(t *testing.T, path string) string {
	raw := make([]byte, 32)
	_, _ = rand.Read(raw)
	token := "ses_" + hex.EncodeToString(raw)
	sum := sha256.Sum256([]byte(token))
	db, err := storage.OpenDB(path)
	require.NoError(t, err)
	defer func() { require.NoError(t, db.Close()) }()
	now := time.Now().Unix()
	res, err := db.Exec(`INSERT INTO sessions (id, user_id, token_hash, client, label, created_at, last_active_at, expires_at)
SELECT ?, id, ?, 'browser', 'crash', ?, ?, ? FROM users WHERE account_status = 'active' ORDER BY created_at, id LIMIT 1`,
		hex.EncodeToString(raw[:16]), hex.EncodeToString(sum[:]), now, now, now+86400)
	require.NoError(t, err)
	n, err := res.RowsAffected()
	require.NoError(t, err)
	require.EqualValues(t, 1, n, "the database has an active person to sign in as")
	return token
}

type server struct {
	cmd  *exec.Cmd
	url  string
	logs *bytes.Buffer
}

func freePort(t *testing.T) int {
	for range 50 {
		port := 12300 + mrand.IntN(100)
		if l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
			_ = l.Close() //nolint:errcheck // a close error says nothing about what the test checks
			return port
		}
	}
	t.Fatal("no free port in 12300-12399")
	return 0
}

// start runs the binary on path; prefix wraps it (a shell that lowers the file size limit, say).
func start(t *testing.T, bin, path string, prefix ...string) *server {
	port := freePort(t)
	args := append(append([]string{}, prefix...), bin)
	cmd := exec.Command(args[0], args[1:]...)
	logs := &bytes.Buffer{}
	cmd.Stdout, cmd.Stderr = logs, logs
	cmd.Env = append(os.Environ(),
		"NEXUL_DB_PATH="+path, fmt.Sprintf("NEXUL_HTTP_ADDR=127.0.0.1:%d", port), fmt.Sprintf("NEXUL_SPA_ORIGIN=http://127.0.0.1:%d", port),
		"NEXUL_AUTH_SECRET="+cmpOr(os.Getenv("NEXUL_AUTH_SECRET"), "crash-harness-secret"),
		"HTTPS_PROXY=http://127.0.0.1:9", "HTTP_PROXY=http://127.0.0.1:9", "NO_PROXY=127.0.0.1,localhost")
	require.NoError(t, cmd.Start())
	return &server{cmd: cmd, url: fmt.Sprintf("http://127.0.0.1:%d", port), logs: logs}
}

func (s *server) waitUp(t *testing.T, within time.Duration) {
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		if resp, err := http.Get(s.url + "/api/about"); err == nil {
			_ = resp.Body.Close() //nolint:errcheck // a close error says nothing about what the test checks
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		if s.cmd.ProcessState != nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("server did not come up within %v:\n%s", within, tail(s.logs.String()))
}

func (s *server) kill() {
	_ = s.cmd.Process.Signal(syscall.SIGKILL) //nolint:errcheck // the server may already be gone
	_ = s.cmd.Wait()                          //nolint:errcheck // a killed process always exits with an error
}

func (s *server) stop() {
	_ = s.cmd.Process.Signal(syscall.SIGINT) //nolint:errcheck // the server may already be gone
	done := make(chan struct{})
	go func() { _ = s.cmd.Wait(); close(done) }() //nolint:errcheck // the test checks the server's data, not its exit code
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		s.kill()
	}
}

func tail(s string) string {
	if len(s) > 4000 {
		return s[len(s)-4000:]
	}
	return s
}

// outcome is what a client learned of a write: a 2xx, another answer, or none because the server died first.
type outcome int

const (
	acked outcome = iota
	refused
	unknown
)

// fact is one write to one field of one record and its outcome; the journal holds them in the order each client sent.
type fact struct {
	key, field, value string
	out               outcome
}

type journal struct {
	mu     sync.Mutex
	facts  []fact
	errors map[int]int
}

// failed counts a 5xx answer; under load with a live server none should come back.
func (j *journal) failed(code int) {
	j.mu.Lock()
	if j.errors == nil {
		j.errors = map[int]int{}
	}
	j.errors[code]++
	j.mu.Unlock()
}

func (j *journal) summary() string {
	n := map[outcome]int{}
	for _, f := range j.facts {
		n[f.out]++
	}
	return fmt.Sprintf("writes: %d acked, %d refused, %d unanswered; 5xx answers %v", n[acked], n[refused], n[unknown], j.errors)
}

func (j *journal) add(f fact) {
	j.mu.Lock()
	j.facts = append(j.facts, f)
	j.mu.Unlock()
}

type client struct {
	url, token string
	http       *http.Client
	j          *journal
	rng        *mrand.Rand
	project    string
	statuses   []string
	channel    string
	tickets    []string
	docs       []string
}

func (c *client) do(method, path, contentType string, body io.Reader) (int, map[string]any, error) {
	req, err := http.NewRequest(method, c.url+path, body)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", contentType)
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }() //nolint:errcheck // a close error says nothing about what the test checks
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out) //nolint:errcheck // an error answer may carry no JSON; the status says what happened
	return resp.StatusCode, out, nil
}

func (c *client) json(method, path string, body any) (outcome, map[string]any) {
	b, _ := json.Marshal(body) //nolint:errcheck // marshalling plain test values cannot fail
	code, out, err := c.do(method, path, "application/json", bytes.NewReader(b))
	if code >= 500 && c.j != nil {
		c.j.failed(code)
	}
	return judge(code, err), out
}

func judge(code int, err error) outcome {
	switch {
	case err != nil:
		return unknown
	case code >= 200 && code < 300:
		return acked
	default:
		return refused
	}
}

func id(out map[string]any) string {
	s, _ := out["id"].(string)
	return s
}

// step sends one random write and journals what it should leave behind; a write needing a record makes one first.
func (c *client) step(n int) {
	ops := []func(int){c.createTicket, c.moveTicket, c.reorderTicket, c.commentOnTicket, c.postInChannel,
		c.createDoc, c.saveDoc, c.trashOrRestoreDoc, c.uploadAttachment}
	i := c.rng.IntN(len(ops))
	switch {
	case len(c.tickets) == 0 && i < 5, i == 4 && c.channel == "":
		i = 0
	case len(c.docs) == 0 && i >= 5:
		i = 5
	}
	ops[i](n)
}

func (c *client) createTicket(n int) {
	title := fmt.Sprintf("crash ticket %d", n)
	out, body := c.json("POST", "/api/tickets", map[string]any{"project_id": c.project, "title": title, "body": "made by the crash harness"})
	if out != acked {
		return
	}
	status, _ := body["status"].(string)
	c.tickets = append(c.tickets, id(body))
	c.j.add(fact{key: "ticket:" + id(body), field: "title", value: title, out: acked})
	c.j.add(fact{key: "ticket:" + id(body), field: "status", value: status, out: acked})
}

func (c *client) moveTicket(int) {
	t, st := c.pick(c.tickets), c.statuses[c.rng.IntN(len(c.statuses))]
	out, _ := c.json("PATCH", "/api/tickets/"+t+"/status", map[string]any{"status": st})
	c.j.add(fact{key: "ticket:" + t, field: "status", value: st, out: out})
}

func (c *client) reorderTicket(int) {
	t := c.pick(c.tickets)
	out, _ := c.json("PATCH", "/api/tickets/"+t+"/position", map[string]any{"position": c.rng.IntN(6)})
	c.j.add(fact{key: "ticket:" + t, field: "position", out: out})
}

func (c *client) commentOnTicket(n int) {
	out, conv := c.json("POST", "/api/chat/tickets/"+c.pick(c.tickets)+"/thread", map[string]any{})
	if out == acked {
		c.post(id(conv), fmt.Sprintf("comment %d", n))
	}
}

func (c *client) postInChannel(n int) { c.post(c.channel, fmt.Sprintf("message %d", n)) }

func (c *client) post(conversation, body string) {
	out, msg := c.json("POST", "/api/chat/conversations/"+conversation+"/messages", map[string]any{"body": body})
	if out == acked {
		c.j.add(fact{key: "message:" + id(msg), field: "body", value: body, out: acked})
	}
}

func (c *client) createDoc(n int) {
	title := fmt.Sprintf("crash doc %d", n)
	out, d := c.json("POST", "/api/docs", map[string]any{"project_id": c.project, "title": title, "body": "first"})
	if out != acked {
		return
	}
	c.docs = append(c.docs, id(d))
	c.j.add(fact{key: "doc:" + id(d), field: "title", value: title, out: acked})
	c.j.add(fact{key: "doc:" + id(d), field: "trashed", value: "0", out: acked})
}

func (c *client) saveDoc(n int) {
	d, title := c.pick(c.docs), fmt.Sprintf("crash doc save %d", n)
	out, _ := c.json("PUT", "/api/docs/"+d, map[string]any{"title": title, "body": fmt.Sprintf("saved %d", n)})
	c.j.add(fact{key: "doc:" + d, field: "title", value: title, out: out})
}

func (c *client) trashOrRestoreDoc(int) {
	d := c.pick(c.docs)
	if c.rng.IntN(2) == 0 {
		out, _ := c.json("DELETE", "/api/docs/"+d, nil)
		c.j.add(fact{key: "doc:" + d, field: "trashed", value: "1", out: out})
		return
	}
	out, _ := c.json("POST", "/api/docs/trash/"+d+"/restore", map[string]any{})
	c.j.add(fact{key: "doc:" + d, field: "trashed", value: "0", out: out})
}

func (c *client) uploadAttachment(n int) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("doc_id", c.pick(c.docs))                       //nolint:errcheck // writing a form in memory cannot fail
	_ = w.WriteField("name", fmt.Sprintf("note-%d.txt", n))          //nolint:errcheck // writing a form in memory cannot fail
	fw, _ := w.CreateFormFile("file", fmt.Sprintf("note-%d.txt", n)) //nolint:errcheck // writing a form in memory cannot fail
	payload := bytes.Repeat([]byte{byte('a' + n%26)}, 1+c.rng.IntN(64<<10))
	_, _ = fw.Write(payload) //nolint:errcheck // writing a form in memory cannot fail
	_ = w.Close()            //nolint:errcheck // writing a form in memory cannot fail
	code, out, err := c.do("POST", "/api/attachments", w.FormDataContentType(), &buf)
	if judge(code, err) == acked {
		c.j.add(fact{key: "attachment:" + id(out), field: "size", value: strconv.Itoa(len(payload)), out: acked})
	}
}

func (c *client) pick(ids []string) string {
	if len(ids) == 0 {
		return "missing"
	}
	return ids[c.rng.IntN(len(ids))]
}

func killCycle(t *testing.T, bin, seed string) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nexul.db")
	data, err := os.ReadFile(seed)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0o600))
	token := signIn(t, path)

	srv := start(t, bin, path)
	srv.waitUp(t, 2*time.Minute)
	project, workspace, statuses := firstProject(t, path)
	boot := &client{url: srv.url, token: token, http: &http.Client{Timeout: 20 * time.Second}}
	_, ch := boot.json("POST", "/api/chat/channels", map[string]any{"workspace_id": workspace, "name": "crash-" + strconv.Itoa(mrand.IntN(1e9))})

	j := &journal{}
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	for i := range 20 {
		c := &client{url: srv.url, token: token, http: &http.Client{Timeout: 20 * time.Second}, j: j, rng: mrand.New(mrand.NewPCG(uint64(i), uint64(time.Now().UnixNano()))), project: project, statuses: statuses, channel: id(ch)}
		wg.Go(func() {
			for n := 0; ctx.Err() == nil; n++ {
				c.step(i*100000 + n)
			}
		})
	}
	time.Sleep(time.Duration(200+mrand.IntN(2800)) * time.Millisecond)
	srv.kill()
	cancel()
	wg.Wait()

	again := start(t, bin, path)
	again.waitUp(t, 2*time.Minute)
	waitOutboxDrained(t, path, again)
	again.stop()
	checkHealthy(t, path)
	checkJournal(t, path, j)
	t.Log(j.summary())
}

// firstProject is the signed-in person's first project, its workspace and its columns.
func firstProject(t *testing.T, path string) (project, workspace string, statuses []string) {
	db := readOnly(t, path)
	defer func() { _ = db.Close() }() //nolint:errcheck // a close error says nothing about what the test checks
	require.NoError(t, db.QueryRow(`SELECT p.id, p.workspace_id FROM projects p
JOIN workspace_members m ON m.workspace_id = p.workspace_id
WHERE m.user_id = (SELECT user_id FROM sessions WHERE label = 'crash' ORDER BY created_at DESC LIMIT 1)
ORDER BY p.position, p.id LIMIT 1`).Scan(&project, &workspace))
	rows, err := db.Query(`SELECT id FROM statuses WHERE project_id = ?`, project)
	require.NoError(t, err)
	defer func() { _ = rows.Close() }() //nolint:errcheck // a close error says nothing about what the test checks
	for rows.Next() {
		var s string
		require.NoError(t, rows.Scan(&s))
		statuses = append(statuses, s)
	}
	require.NoError(t, rows.Err())
	require.NotEmpty(t, statuses)
	return project, workspace, statuses
}

func readOnly(t *testing.T, path string) *sql.DB {
	db, err := testutil.OpenReadOnly(path)
	require.NoError(t, err)
	return db
}

// waitOutboxDrained waits for the restarted server to deliver every committed event, as the outbox promises.
func waitOutboxDrained(t *testing.T, path string, srv *server) {
	db := readOnly(t, path)
	defer func() { _ = db.Close() }() //nolint:errcheck // a close error says nothing about what the test checks
	deadline := time.Now().Add(90 * time.Second)
	var pending int
	for time.Now().Before(deadline) {
		require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM outbox WHERE published = 0`).Scan(&pending))
		if pending == 0 {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("%d committed events still undelivered 90s after restart:\n%s", pending, tail(srv.logs.String()))
}

func checkHealthy(t *testing.T, path string) { checkHealthyBeside(t, path, nil) }

// checkHealthyBeside tolerates the violations an uninterrupted run left too, as a released database may carry them.
func checkHealthyBeside(t *testing.T, path string, baseline map[string]int) {
	db := readOnly(t, path)
	defer func() { _ = db.Close() }() //nolint:errcheck // a close error says nothing about what the test checks
	var verdict string
	require.NoError(t, db.QueryRow(`PRAGMA integrity_check`).Scan(&verdict))
	require.Equal(t, "ok", verdict)
	rows, err := db.Query(`PRAGMA foreign_key_check`)
	require.NoError(t, err)
	broken := 0
	for rows.Next() {
		broken++
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	require.Zero(t, broken, "foreign_key_check")
	got, err := storage.CheckInvariants(context.Background(), db, false)
	require.NoError(t, err)
	for _, v := range got {
		if baseline[v.Name] != v.Count {
			t.Errorf("invariant broken after restart: %s", v)
		}
	}
	// One write is one transaction: a ticket, doc or message never lands without the event that announces it.
	for name, q := range map[string]string{
		"ticket without ticket.created": `SELECT COUNT(*) FROM tickets t WHERE t.title LIKE 'crash ticket %' AND NOT EXISTS (
			SELECT 1 FROM outbox o WHERE o.topic = 'ticket.created' AND json_extract(o.payload, '$.ticket.id') = t.id)`,
		"doc without doc.created": `SELECT COUNT(*) FROM docs d WHERE d.title LIKE 'crash doc%' AND NOT EXISTS (
			SELECT 1 FROM outbox o WHERE o.topic = 'doc.created' AND json_extract(o.payload, '$.doc.id') = d.id)`,
		"message without chat.message.created": `SELECT COUNT(*) FROM messages m WHERE (m.body LIKE 'comment %' OR m.body LIKE 'message %') AND NOT EXISTS (
			SELECT 1 FROM outbox o WHERE o.topic = 'chat.message.created' AND json_extract(o.payload, '$.message.id') = m.id)`,
	} {
		var n int
		require.NoError(t, db.QueryRow(q).Scan(&n))
		require.Zero(t, n, name)
	}
}

// checkJournal holds each field to its answers: the last acked value, or one a later unanswered write may have set.
func checkJournal(t *testing.T, path string, j *journal) {
	db := readOnly(t, path)
	defer func() { _ = db.Close() }() //nolint:errcheck // a close error says nothing about what the test checks
	last := map[string][]fact{}
	for _, f := range j.facts {
		k := f.key + "#" + f.field
		last[k] = append(last[k], f)
	}
	for k, fs := range last {
		if fs[0].field == "position" {
			continue
		}
		allowed := map[string]bool{}
		for _, f := range fs {
			switch f.out {
			case acked:
				allowed = map[string]bool{f.value: true}
			case unknown:
				allowed[f.value] = true
			}
		}
		if len(allowed) == 0 {
			continue
		}
		got, ok := read(t, db, fs[0].key, fs[0].field)
		if !ok {
			t.Errorf("%s: acked, missing after the restart", k)
			continue
		}
		if !allowed[got] {
			t.Errorf("%s: holds %q, the answers allow %v", k, got, allowed)
		}
	}
}

func read(t *testing.T, db *sql.DB, key, field string) (string, bool) {
	kind, id, _ := strings.Cut(key, ":")
	q := map[string]string{
		"ticket#title": `SELECT title FROM tickets WHERE id = ?`, "ticket#status": `SELECT status FROM tickets WHERE id = ?`,
		"message#body": `SELECT body FROM messages WHERE id = ?`, "doc#title": `SELECT title FROM docs WHERE id = ?`,
		"doc#trashed":     `SELECT CASE WHEN deleted_at IS NULL THEN '0' ELSE '1' END FROM docs WHERE id = ?`,
		"attachment#size": `SELECT CAST(length(data) AS TEXT) FROM attachments WHERE id = ?`,
	}[kind+"#"+field]
	require.NotEmpty(t, q, kind+"#"+field)
	var v string
	err := db.QueryRow(q, id).Scan(&v)
	if err == sql.ErrNoRows {
		return "", false
	}
	require.NoError(t, err)
	return v, true
}

// Killed in the pre-upgrade snapshot or once k migrations committed, so inside the next; the restart must finish it.
func TestCrash_KillDuringUpgrade(t *testing.T) {
	cycles := enabled(t)
	released := os.Getenv("NEXUL_CRASH_UPGRADE_DB")
	if released == "" {
		t.Skip("NEXUL_CRASH_UPGRADE_DB names a database a released server wrote")
	}
	bin, err := buildOnce()
	require.NoError(t, err)
	before := appliedCount(t, released)
	pending := len(embeddedMigrations(t)) - before
	require.Positive(t, pending, "the released database has migrations to apply")
	baseline := cleanUpgrade(t, bin, released)
	hit := map[int]bool{}
	for i := range cycles {
		// -1 is the snapshot; k is "k migrations of this upgrade committed".
		target := i%(pending+1) - 1
		t.Run(fmt.Sprintf("cycle-%03d-at-%d", i, target), func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "nexul.db")
			data, err := os.ReadFile(released)
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(path, data, 0o600))
			srv := start(t, bin, path)
			waitFor(t, srv, func() bool {
				if target < 0 {
					tmps, _ := filepath.Glob(filepath.Join(dir, "backups", "*.tmp")) //nolint:errcheck // the pattern is fixed and valid
					return len(tmps) > 0
				}
				return appliedCount(t, path) >= before+target
			})
			srv.kill()
			hit[appliedCount(t, path)-before] = true
			again := start(t, bin, path)
			again.waitUp(t, 5*time.Minute)
			again.stop()
			require.Equal(t, before+pending, appliedCount(t, path), "every migration recorded once after the second start")
			checkHealthyBeside(t, path, baseline)
		})
	}
	t.Logf("killed with %d distinct migration counts committed, of %d pending", len(hit), pending)
}

// Killed past the WAL's checkpoint size, or after writes fail on a file size cap as on a full disk; both restart whole.
func TestCrash_KillAtACheckpointOrAFullDisk(t *testing.T) {
	cycles := enabled(t)
	bin, err := buildOnce()
	require.NoError(t, err)
	seed := filepath.Join(t.TempDir(), "seed.db")
	freshSeed(t, seed)
	for i := range cycles {
		t.Run(fmt.Sprintf("cycle-%03d", i), func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "nexul.db")
			data, err := os.ReadFile(seed)
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(path, data, 0o600))
			token := signIn(t, path)
			var srv *server
			full := i%2 == 1
			if full {
				// ulimit -f counts 1024-byte blocks: the database may grow by about 4 MiB.
				srv = start(t, bin, path, "sh", "-c", fmt.Sprintf("ulimit -f %d; exec \"$0\"", len(data)/1024+4096))
			} else {
				srv = start(t, bin, path)
			}
			srv.waitUp(t, 2*time.Minute)
			project, _, statuses := firstProject(t, path)
			j := &journal{}
			ctx, cancel := context.WithCancel(context.Background())
			var wg sync.WaitGroup
			for c := range 20 {
				cl := &client{url: srv.url, token: token, http: &http.Client{Timeout: 20 * time.Second}, j: j, rng: mrand.New(mrand.NewPCG(uint64(c), uint64(time.Now().UnixNano()))), project: project, statuses: statuses}
				wg.Go(func() {
					for n := 0; ctx.Err() == nil; n++ {
						cl.step(c*100000 + n)
					}
				})
			}
			until := time.Now().Add(time.Duration(1000+mrand.IntN(3000)) * time.Millisecond)
			waitFor(t, srv, func() bool {
				if full {
					return time.Now().After(until)
				}
				return walSize(path) > 4<<20
			})
			srv.kill()
			cancel()
			wg.Wait()
			again := start(t, bin, path)
			again.waitUp(t, 2*time.Minute)
			waitOutboxDrained(t, path, again)
			again.stop()
			checkHealthy(t, path)
			checkJournal(t, path, j)
			t.Log(j.summary())
		})
	}
}

// cleanUpgrade upgrades a copy with nobody killing it and returns the invariant violations it leaves.
func cleanUpgrade(t *testing.T, bin, released string) map[string]int {
	path := filepath.Join(t.TempDir(), "nexul.db")
	data, err := os.ReadFile(released)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0o600))
	srv := start(t, bin, path)
	srv.waitUp(t, 5*time.Minute)
	srv.stop()
	db := readOnly(t, path)
	defer func() { _ = db.Close() }() //nolint:errcheck // a close error says nothing about what the test checks
	got, err := storage.CheckInvariants(context.Background(), db, false)
	require.NoError(t, err)
	out := map[string]int{}
	for _, v := range got {
		out[v.Name] = v.Count
		t.Logf("an uninterrupted upgrade leaves %s", v)
	}
	return out
}

func walSize(path string) int64 {
	fi, err := os.Stat(path + "-wal")
	if err != nil {
		return 0
	}
	return fi.Size()
}

// waitFor polls cond until it holds or a minute passes.
func waitFor(t *testing.T, srv *server, cond func() bool) {
	deadline := time.Now().Add(time.Minute)
	for time.Now().Before(deadline) && !cond() && srv.cmd.ProcessState == nil {
		time.Sleep(time.Millisecond)
	}
}

func appliedCount(t *testing.T, path string) int {
	db, err := testutil.OpenReadOnly(path)
	require.NoError(t, err)
	defer func() { _ = db.Close() }() //nolint:errcheck // a close error says nothing about what the test checks
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&n); err != nil {
		return 0
	}
	return n
}

func embeddedMigrations(t *testing.T) []string {
	db, err := storage.OpenDB(filepath.Join(t.TempDir(), "probe.db"))
	require.NoError(t, err)
	defer func() { _ = db.Close() }() //nolint:errcheck // a close error says nothing about what the test checks
	pending, err := storage.Pending(db)
	require.NoError(t, err)
	return pending
}
