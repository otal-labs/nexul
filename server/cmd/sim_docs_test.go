package main

import (
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/docs"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/textedit"
)

// simFolder is a doc folder: whether its docs take an agent's text only through review, and the folders it sits in.
type simFolder struct {
	id     string
	review bool
	// chain is the entities whose rules reach a doc in it: each enclosing folder, outermost first, then itself.
	chain []string
}

// simDoc is the model's doc. Every write adds one word of its own to the body, so the body says whose writes landed.
type simDoc struct {
	id      string
	folder  *simFolder
	trashed bool
	purged  bool
	// reviewed are the words in the body a person wrote or accepted, or that were there when review began for the doc.
	reviewed map[string]bool
	// open are the change requests waiting on it, by id, each with the word it would add.
	open []*simChange
}

type simChange struct{ id, word string }

func (m *simModel) liveDocs() []*simDoc {
	var out []*simDoc
	for _, d := range m.docs {
		if !d.purged {
			out = append(out, d)
		}
	}
	return out
}

// chain is the entities whose rules reach the doc, outermost first.
func (d *simDoc) chain() []string { return append(slices.Clone(d.folder.chain), "doc:"+d.id) }

const (
	simMaxDocs = 8
	simDocEnd  = "zz-end"
)

var simDocWord = regexp.MustCompile(`zz-w\d+`)

// word is a fresh word for one write.
func (w *simWorld) word() string {
	w.m.words++
	return fmt.Sprintf("zz-w%d", w.m.words)
}

// seedDocs takes the project's own folders as they are, rules and nesting included, and adds one the third person is
// denied and one that requires review.
func (w *simWorld) seedDocs() {
	t, owner := w.t, w.as(w.actors[0])
	rows, err := w.db.Query(`SELECT id, parent_id, review_required FROM doc_folders WHERE project_id = ? ORDER BY is_default DESC,
		(SELECT COUNT(*) FROM permission_overwrites o WHERE o.resource_type = 'folder' AND o.resource_id = doc_folders.id) DESC, id`, w.project)
	require.NoError(t, err)
	parents := map[string]string{}
	for rows.Next() {
		f, parent := &simFolder{}, ""
		require.NoError(t, rows.Scan(&f.id, &parent, &f.review))
		parents[f.id] = parent
		if len(w.m.folders) < 4 {
			w.m.folders = append(w.m.folders, f)
		}
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	for _, f := range w.m.folders {
		for id := f.id; id != ""; id = parents[id] {
			f.chain = append([]string{"folder:" + id}, f.chain...)
		}
	}
	denied := w.actors[2].actor.ID
	restricted, err := w.svc.docsSvc.CreateFolder(owner, w.project, "", "Sim restricted")
	require.NoError(t, err)
	deny := permissions.SetOf(permissions.DocsRead, permissions.DocsWrite, permissions.DocsThread, permissions.DocsDelete)
	require.NoError(t, w.store.Access.Set(w.ctx, "folder", restricted.ID, denied, nil, deny))
	w.m.rule("folder:"+restricted.ID, "user:"+denied).deny = deny
	reviewed, err := w.svc.docsSvc.CreateFolder(owner, w.project, "", "Sim reviewed")
	require.NoError(t, err)
	_, err = w.svc.docsSvc.SetFolderReview(identitytest.OwnDevice(owner), reviewed.ID, true)
	require.NoError(t, err)
	w.m.folders = append(w.m.folders, &simFolder{id: restricted.ID, chain: []string{"folder:" + restricted.ID}}, &simFolder{id: reviewed.ID, review: true, chain: []string{"folder:" + reviewed.ID}})
}

// deletesDoc is the model's answer to whether a may trash, restore or purge d: an action on a doc needs reading it.
func (w *simWorld) deletesDoc(a simActor, d *simDoc) bool {
	return w.m.can(a, permissions.DocsRead, w.project, d.chain()...) && w.m.can(a, permissions.DocsDelete, w.project, d.chain()...)
}

// writesFolder is the model's answer to whether a may put a doc in f or change f: it reads and writes docs there.
func (w *simWorld) writesFolder(a simActor, f *simFolder) bool {
	return w.m.can(a, permissions.DocsRead, w.project, f.chain...) && w.m.can(a, permissions.DocsWrite, w.project, f.chain...)
}

// readsDoc is the model's answer to whether a may read d: never in the trash, and by the rules on its folder and itself.
func (w *simWorld) readsDoc(a simActor, d *simDoc) bool {
	return !d.trashed && w.m.can(a, permissions.DocsRead, w.project, d.chain()...)
}

func (w *simWorld) mayDoc(a simActor, d *simDoc, action permissions.Action) bool {
	return w.readsDoc(a, d) && w.m.can(a, action, w.project, d.chain()...)
}

var simDocOps = []simOpDef{
	{kind: "doc.create", weight: 6, run: func(w *simWorld, a simActor, op simOp) {
		if len(w.m.docs) >= simMaxDocs {
			return
		}
		folder, word := pick(w.m.folders, op.A), w.word()
		body := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"` + word + " " + simDocEnd + `"}]}]}`
		d, err := w.svc.docsSvc.CreateInFolder(w.as(a), w.project, folder.id, fmt.Sprintf("Doc %d", len(w.m.docs)+1), body)
		w.classified("doc create", err)
		may := w.writesFolder(a, folder) && (a.person() || !folder.review)
		if may != (err == nil) {
			w.violate("a doc is created by who may write docs, and in a Require-review folder only by a person", "%s in folder review=%v: may=%v, got %v", a.name, folder.review, may, err)
			return
		}
		if err != nil {
			return
		}
		w.m.docs = append(w.m.docs, &simDoc{id: d.ID, folder: folder, reviewed: map[string]bool{word: a.person()}})
		w.m.rule("doc:"+d.ID, "user:"+a.actor.ID).allow = permissions.CreatorGrant
	}},
	{kind: "doc.edit", weight: 10, run: func(w *simWorld, a simActor, op simOp) {
		d := pick(w.m.liveDocs(), op.A)
		if d == nil {
			return
		}
		word := w.word()
		body, err := w.svc.docsSvc.ExportMarkdown(w.as(a), d.id)
		if err == nil {
			_, err = w.svc.docsSvc.Update(w.as(a), d.id, "Doc edited", strings.Replace(body, simDocEnd, word+" "+simDocEnd, 1))
		}
		w.classified("doc edit", err)
		may := w.mayDoc(a, d, permissions.DocsWrite) && (a.person() || !d.folder.review)
		if may != (err == nil) {
			w.violate("a doc is edited by who may write it, and in a Require-review folder only by a person", "%s on %s (review=%v trashed=%v): may=%v, got %v", a.name, d.id, d.folder.review, d.trashed, may, err)
			return
		}
		if err == nil && a.person() {
			d.reviewed[word] = true
		}
	}},
	{kind: "doc.propose", weight: 8, run: func(w *simWorld, a simActor, op simOp) {
		d := pick(w.m.liveDocs(), op.A)
		if d == nil || len(d.open) >= 8 {
			return
		}
		word := w.word()
		c, err := w.svc.docsSvc.ProposeChange(w.as(a), d.id, []textedit.Edit{{Find: simDocEnd, Replace: word + " " + simDocEnd}})
		w.classified("propose a change", err)
		may := w.mayDoc(a, d, permissions.DocsThread)
		if may != (err == nil) {
			w.violate("a change is proposed by who may read the doc and talk about it", "%s on %s: may=%v, got %v", a.name, d.id, may, err)
			return
		}
		if err == nil {
			d.open = append(d.open, &simChange{id: c.ID, word: word})
		}
	}},
	{kind: "doc.decide", weight: 8, run: func(w *simWorld, a simActor, op simOp) {
		d := pick(w.m.liveDocs(), op.A)
		if d == nil || len(d.open) == 0 {
			return
		}
		c, accept := d.open[op.B%len(d.open)], op.B%3 != 0
		own, err := w.own(a)
		if err == nil && accept {
			_, err = w.svc.docsSvc.AcceptChange(own, d.id, c.id)
		}
		if err == nil && !accept {
			err = w.svc.docsSvc.DeclineChange(own, d.id, c.id)
		}
		w.classified("decide a change", err)
		may := a.person() && w.mayDoc(a, d, permissions.DocsWrite)
		if may != (err == nil) {
			w.violate("only a person in their browser who may write the doc decides a change request", "%s on %s (accept=%v): may=%v, got %v", a.name, d.id, accept, may, err)
			return
		}
		if err != nil {
			return
		}
		d.open = slices.DeleteFunc(d.open, func(o *simChange) bool { return o == c })
		if accept {
			d.reviewed[c.word] = true
		}
	}},
	{kind: "doc.trash", weight: 5, run: func(w *simWorld, a simActor, op simOp) {
		d := pick(w.m.liveDocs(), op.A)
		if d == nil {
			return
		}
		err := w.svc.docsSvc.Delete(w.as(a), d.id)
		w.classified("doc delete", err)
		may := !d.trashed && w.deletesDoc(a, d)
		if may != (err == nil) {
			w.violate("a doc goes to the trash by who may delete it", "%s on %s (trashed=%v): may=%v, got %v", a.name, d.id, d.trashed, may, err)
			return
		}
		if err == nil {
			d.trashed = true
		}
	}},
	{kind: "doc.untrash", weight: 4, run: func(w *simWorld, a simActor, op simOp) {
		d := pick(w.m.liveDocs(), op.A)
		if d == nil {
			return
		}
		_, err := w.svc.docsSvc.RestoreFromTrash(w.as(a), d.id)
		w.classified("doc restore", err)
		may := d.trashed && w.deletesDoc(a, d)
		if may != (err == nil) {
			w.violate("a doc comes back from the trash by who may delete it", "%s on %s (trashed=%v): may=%v, got %v", a.name, d.id, d.trashed, may, err)
			return
		}
		if err == nil {
			d.trashed = false
		}
	}},
	{kind: "doc.purge", weight: 3, run: func(w *simWorld, a simActor, op simOp) {
		d := pick(w.m.liveDocs(), op.A)
		if d == nil {
			return
		}
		own, err := w.own(a)
		if err == nil {
			err = w.svc.docsSvc.Purge(own, d.id)
		}
		w.classified("doc purge", err)
		may := a.person() && d.trashed && w.deletesDoc(a, d)
		if may != (err == nil) {
			w.violate("only a person in their browser deletes a trashed doc for good", "%s on %s (trashed=%v): may=%v, got %v", a.name, d.id, d.trashed, may, err)
			return
		}
		if err == nil {
			d.purged = true
		}
	}},
	{kind: "doc.move", weight: 6, run: func(w *simWorld, a simActor, op simOp) {
		d, to := pick(w.m.liveDocs(), op.A), pick(w.m.folders, op.B)
		if d == nil || d.folder == to {
			return
		}
		_, err := w.svc.docsSvc.MoveToFolder(w.as(a), d.id, to.id)
		w.classified("doc move", err)
		if !w.mayDoc(a, d, permissions.DocsWrite) || !w.writesFolder(a, to) || (!a.person() && (d.folder.review || to.review)) {
			w.expect(err != nil, "a doc is moved by who may write it and its new folder, and into or out of a Require-review folder only by a person", "%s moved %s", a.name, d.id)
			return
		}
		if err != nil {
			return
		}
		d.folder = to
		// A person's move into a Require-review folder is that person's decision about every word in it.
		if a.person() {
			w.review(d)
		}
	}},
	{kind: "folder.review", weight: 3, run: func(w *simWorld, a simActor, op simOp) {
		f, on := pick(w.m.folders, op.A), op.B%2 == 0
		own, err := w.own(a)
		if err == nil {
			_, err = w.svc.docsSvc.SetFolderReview(own, f.id, on)
		}
		w.classified("folder review", err)
		may := a.person() && w.writesFolder(a, f)
		if may != (err == nil) {
			w.violate("only a person in their browser who may write docs switches Require review", "%s: may=%v, got %v", a.name, may, err)
			return
		}
		if err != nil {
			return
		}
		// Switching review on takes every doc in the folder as it stands.
		if on && !f.review {
			for _, d := range w.m.liveDocs() {
				if d.folder == f {
					w.review(d)
				}
			}
		}
		f.review = on
	}},
	{kind: "doc.read", weight: 10, run: func(w *simWorld, a simActor, op simOp) {
		d := pick(w.m.liveDocs(), op.A)
		if d == nil {
			return
		}
		ctx, may := w.as(a), w.readsDoc(a, d)
		_, getErr := w.svc.docsSvc.Get(ctx, d.id)
		// Versions are pruned to the newest kept ones, so the oldest left stands for the history.
		var oldest int
		if err := w.db.QueryRow(`SELECT COALESCE(MIN(version), 1) FROM doc_versions WHERE doc_id = ?`, d.id).Scan(&oldest); err != nil {
			w.violate("the store answers", "read the versions of doc %s: %v", d.id, err)
			return
		}
		_, versionErr := w.svc.docsSvc.GetVersion(ctx, d.id, oldest)
		_, versionsErr := w.svc.docsSvc.ListVersions(ctx, d.id)
		_, historyErr := w.svc.docsSvc.History(ctx, d.id)
		_, exportErr := w.svc.docsSvc.ExportMarkdown(ctx, d.id)
		_, changesErr := w.svc.docsSvc.ChangeRequestsOf(ctx, d.id)
		_, watchersErr := w.svc.docsSvc.Watchers(ctx, d.id)
		for path, err := range map[string]error{"get": getErr, "version": versionErr, "versions": versionsErr, "history": historyErr, "export": exportErr, "change requests": changesErr, "watchers": watchersErr} {
			w.classified("doc "+path, err)
			if may != (err == nil) {
				w.violate("a doc is read exactly by who may read it, and a trashed one by nobody", "%s read %s of %s (trashed=%v): may=%v, got %v", a.name, path, d.id, d.trashed, may, err)
				return
			}
		}
		listed, err := w.svc.docsSvc.ListByProject(ctx, w.project)
		w.classified("doc list", err)
		in := slices.ContainsFunc(listed, func(item *docs.DocListItem) bool { return item.ID == d.id })
		if in != may {
			w.violate("a doc is listed exactly to who may read it, and a trashed one to nobody", "%s lists %s (trashed=%v): may=%v, listed=%v (%v)", a.name, d.id, d.trashed, may, in, err)
			return
		}
		found, err := w.svc.docsSvc.Search(ctx, simDocEnd, 50)
		w.classified("doc search", err)
		in = slices.ContainsFunc(found, func(r docs.SearchResult) bool { return r.ID == d.id })
		if in && !may {
			w.violate("search finds no doc its reader may not read, nor a trashed one", "%s found %s (trashed=%v)", a.name, d.id, d.trashed)
		}
	}},
}

// review marks every word the doc's body holds now as reviewed.
func (w *simWorld) review(d *simDoc) {
	var body string
	if err := w.db.QueryRow(`SELECT body FROM docs WHERE id = ?`, d.id).Scan(&body); err != nil {
		w.violate("the store answers", "read doc %s: %v", d.id, err)
		return
	}
	for _, word := range simDocWord.FindAllString(body, -1) {
		d.reviewed[word] = true
	}
}

// simRuleDocs: a doc is in the trash exactly when the model says so and gone once deleted for good, and a doc in a
// Require-review folder holds no word that a person neither wrote, accepted nor found there when review began.
func simRuleDocs(w *simWorld) {
	stored := map[string][3]string{}
	for _, d := range w.m.docs {
		var body, folder string
		var deleted sql.NullInt64
		err := w.db.QueryRow(`SELECT body, folder_id, deleted_at FROM docs WHERE id = ?`, d.id).Scan(&body, &folder, &deleted)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			w.violate("the store answers", "read doc %s: %v", d.id, err)
			return
		}
		stored[d.id] = [3]string{body, folder, fmt.Sprint(deleted.Valid)}
	}
	for _, d := range w.m.docs {
		got, exists := stored[d.id]
		if exists == d.purged {
			w.violate("a doc is gone exactly once it is deleted for good", "doc %s: stored=%v, purged=%v", d.id, exists, d.purged)
			return
		}
		if d.purged {
			continue
		}
		if got[1] != d.folder.id || got[2] != fmt.Sprint(d.trashed) {
			w.violate("a doc keeps its folder and its place in or out of the trash", "doc %s: folder %s trashed %s, the model %s %v", d.id, got[1], got[2], d.folder.id, d.trashed)
			return
		}
		if !d.folder.review {
			continue
		}
		words := simDocWord.FindAllString(got[0], -1)
		for _, word := range words {
			if !d.reviewed[word] {
				w.violate("no text reaches a doc in a Require-review folder without a person's review", "doc %s holds %s, which no person wrote or accepted: %s", d.id, word, strings.Join(words, " "))
				return
			}
		}
	}
}

// own is a's request as the proof a person's decision takes: only a person in their own browser has one, and any other
// caller meets the refusal the HTTP adapter gives before the use-case.
func (w *simWorld) own(a simActor) (identity.OwnDevice, error) {
	own, ok := identity.OwnDeviceFrom(w.as(a))
	if ok != a.person() {
		w.violate("only a person in their own browser decides", "%s: proof of a person's own device %v", a.name, ok)
	}
	if !ok {
		return own, apperrs.ErrForbidden
	}
	return own, nil
}
