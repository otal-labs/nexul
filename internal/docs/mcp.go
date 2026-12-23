package docs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"time"

	"github.com/otal-labs/nexul/internal/docs/richtext"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/textedit"
)

// docResult is a doc as the model reads it: the body as markdown, never the stored rich-text tree.
type docResult struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"project_id"`
	FolderID  string    `json:"folder_id"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	Version   int       `json:"version"`
	Archived  bool      `json:"archived"`
	Locked    bool      `json:"locked"`
	UpdatedAt time.Time `json:"updated_at"`
	// Watchers are the people who get the doc's change notifications; Watching says whether the caller is one.
	Watchers []watcherResult `json:"watchers"`
	Watching bool            `json:"watching"`
	// Clarification is the doc's rounds of questions and answers, empty until a Clarify via AI run opens one.
	Clarification *Clarification `json:"clarification"`
	// Note says a retrospective was written before, or how many of its timeline lines were left out.
	Note string `json:"note,omitempty"`
	// FolderGone is set by a restore that found the doc's folder deleted, so the doc went to the default folder.
	FolderGone bool `json:"folder_gone,omitzero"`
	// CurrentVersion is set only when an older version is shown in place of the current one.
	CurrentVersion int `json:"current_version,omitempty"`
	// Versions is doc_get's newest versions, without bodies.
	Versions []VersionSummary `json:"versions,omitempty"`
	// ShareLinks is doc_get's live links anyone holding one can open, without the links themselves.
	ShareLinks []*ShareLink `json:"share_links,omitempty"`
	// ChangeRequests counts the open change requests, whose edits only a person reviewing them reads.
	ChangeRequests int `json:"change_requests,omitzero"`
	// ChangeRequestID is the change request a propose saved instead of a version.
	ChangeRequestID string `json:"change_request_id,omitempty"`
}

type watcherResult struct {
	UserID string        `json:"user_id"`
	Source WatcherSource `json:"source"`
}

type docListIn struct {
	Query           string `json:"query,omitempty" jsonschema:"Full-text search over titles and bodies, such as deploy rollback. A by_meaning row has none of the words, is only close in sense and not in total."`
	ProjectID       string `json:"project_id,omitempty" jsonschema:"Only docs in this project, from project_list."`
	FolderID        string `json:"folder_id,omitempty" jsonschema:"Only docs in this folder, from project_get's doc_folders."`
	IncludeArchived bool   `json:"include_archived,omitzero" jsonschema:"Also list archived docs when browsing without a query."`
	Trash           bool   `json:"trash,omitzero" jsonschema:"List the trash instead, newest deleted first."`
	mcptool.PageArgs
}

type docGetIn struct {
	ID      string `json:"id" jsonschema:"The doc's id, from doc_list."`
	Version int    `json:"version,omitzero" jsonschema:"Read this version, not the current one."`
}

type docCreateIn struct {
	ProjectID   string `json:"project_id" jsonschema:"The project's id, from project_list."`
	Title       string `json:"title,omitempty" jsonschema:"The doc's title. Required unless clone_from_id is set."`
	Body        string `json:"body,omitempty" jsonschema:"The doc's body, as markdown. An html-page fence runs as a sandboxed page, styled by the app's CSS vars (--foreground, --card, --border, --brand)."`
	FolderID    string `json:"folder_id,omitempty" jsonschema:"The folder of project_id for the new doc, from project_get's doc_folders; omit for the default folder, Main. Not allowed with clone_from_id."`
	CloneFromID string `json:"clone_from_id,omitempty" jsonschema:"A doc to copy, from doc_list, with its attachments, into project_id; its own project_id duplicates it there."`
	EpisodeID   string `json:"episode_id,omitempty" jsonschema:"A resolved episode, from stack_get: writes its retrospective into its stack's project, or returns the one written; omit title and body."`
}

type docUpdateIn struct {
	ID       string  `json:"id" jsonschema:"The doc's id, from doc_list."`
	Restore  bool    `json:"restore,omitzero" jsonschema:"true takes the doc out of the trash first, into its folder or Main."`
	Title    *string `json:"title,omitempty" jsonschema:"New title."`
	Body     *string `json:"body,omitempty" jsonschema:"New body as markdown, replacing the whole body."`
	Archived *bool   `json:"archived,omitempty" jsonschema:"true archives the doc (hidden from search), false restores it."`
	Locked   *bool   `json:"locked,omitempty" jsonschema:"true locks the doc read-only so its title and body refuse edits, false unlocks it."`
	FolderID *string `json:"folder_id,omitempty" jsonschema:"Moves the doc to this folder of its own project, from project_get's doc_folders; a locked doc moves too."`
	Watch    *bool   `json:"watch,omitempty" jsonschema:"true makes you a watcher, so its edits reach your notifications; false stops that, and your own later edits do not start it again."`
	// A link is minted only in the web app (ADR 0261), so there is nothing here to create one.
	RevokeShareLink string `json:"revoke_share_link,omitempty" jsonschema:"Revokes this share link, by id from doc_get."`

	RevertToVersion *int `json:"revert_to_version,omitempty" jsonschema:"Restore this version, listed by doc_get, as a new one. Send it alone."`

	Edits   []textedit.Edit `json:"edits,omitempty" jsonschema:"Replace text in the body instead of resending it."`
	Propose bool            `json:"propose,omitzero" jsonschema:"true saves edits as a change request for a person to accept; a review folder forces it."`

	Answers             []clarifyAnswerIn   `json:"answers,omitempty" jsonschema:"Answers to the doc's clarification questions, by question id from doc_get's clarification; each replaces that question's answer, clears it, or skips it. Works on a locked doc."`
	Questions           []clarifyQuestionIn `json:"questions,omitempty" jsonschema:"The running Clarify round's questions, posted once, only by that round's own run. Post them, then end the turn."`
	AnythingElseReply   *string             `json:"anything_else_reply,omitempty" jsonschema:"One-line reply to the previous round's Anything else? text, when it had one; from the running Clarify round's run only."`
	NoGaps              bool                `json:"no_gaps,omitzero" jsonschema:"true from the running Clarify round's run when no gaps are left, sent with body as the whole rewritten doc (it goes through the lock the run holds). Instead of questions; no title."`
	ClarificationClosed *bool               `json:"clarification_closed,omitempty" jsonschema:"true closes the doc's clarification; a new round started with play_run reopens it."`
	// basedOn is the version edits were applied to, so the save refuses once another lands in between.
	basedOn int
}

// editAttempts bounds how often edits are applied again after another save landed between their read and their save.
const editAttempts = 5

type clarifyAnswerIn struct {
	QuestionID string   `json:"question_id" jsonschema:"The question's id, from doc_get's clarification rounds."`
	Selected   []string `json:"selected,omitempty" jsonschema:"The picked options' labels."`
	Text       string   `json:"text,omitempty" jsonschema:"A free-text answer, alone or beside the picked options."`
	Skip       bool     `json:"skip,omitzero" jsonschema:"true skips the question instead of answering it; omit selected and text."`
	Clear      bool     `json:"clear,omitzero" jsonschema:"true makes the question unanswered again; omit the other fields."`
}

type clarifyQuestionIn struct {
	Question    string          `json:"question" jsonschema:"The question, in plain words."`
	Why         string          `json:"why,omitempty" jsonschema:"One line on why the doc needs this answer."`
	Options     []clarifyOption `json:"options,omitempty" jsonschema:"Two to four choices to pick from, each standing on its own; only the first may be labelled (Suggested). A free-text box is always offered beside them."`
	MultiSelect bool            `json:"multi_select,omitzero" jsonschema:"true lets several options be picked."`
}

type clarifyOption struct {
	Label       string `json:"label" jsonschema:"The option's short label."`
	Description string `json:"description,omitempty" jsonschema:"One line explaining the option."`
}

type docDeleteIn struct {
	ID string `json:"id" jsonschema:"The doc's id, from doc_list."`
}

// MCPTools returns the docs tools.
func MCPTools(s *Service) []mcptool.Tool {
	return []mcptool.Tool{docListTool(s), docGetTool(s), docCreateTool(s), docUpdateTool(s), docDeleteTool(s)}
}

func docListTool(s *Service) mcptool.Tool {
	return mcptool.New("doc_list", "List docs",
		"Lists docs by title, or full-text searches them when query is set, optionally within one project or one folder. "+
			"A folder groups a project's docs, and may nest: every doc lives in exactly one, the default folder Main unless placed elsewhere, and project_get lists them. "+
			"Use it to find a doc's id, then doc_get to read its body. "+
			"Returns items without bodies, each with its folder_id, ranked by relevance with a query and oldest first without one.",
		mcptool.Hints{ReadOnly: true, Local: true},
		func(ctx context.Context, in docListIn) (any, error) {
			f := DocFilter{ProjectID: in.ProjectID, FolderID: in.FolderID, Query: in.Query, IncludeArchived: in.IncludeArchived, Trash: in.Trash}
			found, err := s.SearchDocs(ctx, f, in.Window())
			if err != nil {
				return nil, err
			}
			page := mcptool.PageOf(found.Items, found.All, in.Window())
			page.Total = found.Words
			return page, nil
		})
}

func docGetTool(s *Service) mcptool.Tool {
	return mcptool.New("doc_get", "Get doc",
		"Returns one doc with its body as markdown, its folder_id, version, and archived and locked state. "+
			"It returns its watchers, the people its edits notify (its creator, editors, and anyone who chose to watch), with watching true when you are one, "+
			"and its clarification: every round of questions with their answers, each round's Anything else? text and reply, whether a round is running, and whether it is closed. "+
			"It lists its versions; version reads one, and current_version names the live one. "+
			"Use it after doc_list, and before doc_update so you edit the current text.",
		mcptool.Hints{ReadOnly: true, Local: true},
		func(ctx context.Context, in docGetIn) (any, error) {
			d, err := s.Get(ctx, in.ID)
			if err != nil {
				return nil, err
			}
			out, err := toDocResult(ctx, s, d)
			if err != nil {
				return nil, err
			}
			h, err := s.History(ctx, in.ID)
			if err != nil {
				return nil, err
			}
			out.Versions = h.Versions[:min(len(h.Versions), KeptUnnamedVersions)]
			if out.ShareLinks, err = s.ShareLinks(ctx, d.ID); err != nil {
				return nil, err
			}
			if out.ChangeRequests, err = s.OpenChangeCount(ctx, d.ID); err != nil {
				return nil, err
			}
			if in.Version == 0 {
				return out, nil
			}
			v, err := s.GetVersion(ctx, in.ID, in.Version)
			if err != nil {
				return nil, err
			}
			return withVersion(out, v)
		})
}

// withVersion shows an older version's title and body in place of the current ones.
func withVersion(out docResult, v *DocVersion) (docResult, error) {
	md, err := richtext.ToMarkdown(v.Body)
	if err != nil {
		return docResult{}, fmt.Errorf("render doc %s version %d: %w", out.ID, v.Version, err)
	}
	out.CurrentVersion = out.Version
	out.Version, out.Title, out.Body = v.Version, v.Title, md
	return out, nil
}

func docCreateTool(s *Service) mcptool.Tool {
	return mcptool.New("doc_create", "Create doc",
		"Creates a doc in a project from a markdown title and body, or copies one with clone_from_id, and makes you its owner. "+
			"Use it for what people read to decide what to build: requirements, product scope, acceptance criteria, business processes, plans, reports, and product research, such as a market survey. "+
			"Guidance that steers implementation, such as technical research, architecture, coding standards, and library choices, belongs in memory_create, unless the person asked for a doc; a mixed deliverable splits into a doc and a memory that link each other. "+
			"A copy goes in the destination's default folder, or beside the original within its own project. "+
			"project_get lists a project's folders and project_update creates them.",
		mcptool.Hints{Additive: true, Local: true},
		func(ctx context.Context, in docCreateIn) (any, error) {
			if in.EpisodeID != "" {
				return writeRetrospective(withViaMCP(ctx), s, in)
			}
			d, err := createOrClone(withViaMCP(ctx), s, in)
			if err != nil {
				return nil, err
			}
			return toDocResult(ctx, s, d)
		})
}

func writeRetrospective(ctx context.Context, s *Service, in docCreateIn) (any, error) {
	if in.Title != "" || in.Body != "" || in.CloneFromID != "" {
		return nil, fmt.Errorf("%w: episode_id writes the retrospective's own title and body; omit title, body and clone_from_id, then change it with doc_update", apperrs.ErrInvalid)
	}
	if s.retros == nil {
		return nil, fmt.Errorf("%w: episode %s", apperrs.ErrNotFound, in.EpisodeID)
	}
	docID, note, err := s.retros.WriteRetrospective(ctx, in.EpisodeID, in.FolderID)
	if err != nil {
		return nil, err
	}
	d, err := s.Get(ctx, docID)
	if err != nil {
		return nil, err
	}
	out, err := toDocResult(ctx, s, d)
	out.Note = note
	return out, err
}

func createOrClone(ctx context.Context, s *Service, in docCreateIn) (*Doc, error) {
	if in.CloneFromID == "" {
		return s.CreateInFolder(ctx, in.ProjectID, in.FolderID, in.Title, in.Body)
	}
	if in.Title != "" || in.Body != "" || in.FolderID != "" {
		return nil, fmt.Errorf("%w: clone_from_id copies the source's title and body into a default place; omit title, body, and folder_id, then change the copy with doc_update", apperrs.ErrInvalid)
	}
	return s.Clone(ctx, in.CloneFromID, in.ProjectID)
}

func docUpdateTool(s *Service) mcptool.Tool {
	return mcptool.New("doc_update", "Update doc",
		"Changes a doc's title, body, folder, archived or locked state, or whether you watch it. "+
			"A new title or body saves a new version; read the doc with doc_get first, because body replaces the whole body. "+
			"A locked doc refuses title and body changes until locked false, which you may send with the edit to unlock first; "+
			"a doc play locks its doc when its run starts and leaves it locked, "+
			"except a Clarify via AI or Update doc via AI run, which unlocks it when it ends if that run took the lock. "+
			"A title or body edit makes you a watcher unless you stopped watching it; watch true or false starts or stops that for you alone. "+
			"Questions, anything_else_reply, and no_gaps are for the running Clarify via AI or Update doc via AI round's own run.",
		mcptool.Hints{Idempotent: true, Local: true},
		func(ctx context.Context, in docUpdateIn) (any, error) {
			gone, err := restoreDoc(ctx, s, in)
			if err != nil {
				return nil, err
			}
			if c, err := proposeDoc(ctx, s, in); c != nil || err != nil {
				return proposed(ctx, s, in.ID, c, restoredStep(in), err)
			}
			d, err := saveDoc(ctx, s, in)
			if err != nil {
				return nil, err
			}
			if in.RevokeShareLink != "" {
				if err := s.RevokeShareLink(ctx, in.ID, in.RevokeShareLink); err != nil {
					return nil, stepErr(append(restoredStep(in), updatedFields(in)...), "revoke_share_link", err)
				}
			}
			out, err := toDocResult(ctx, s, d)
			out.FolderGone = gone
			return out, err
		}).With(mcptool.Only("no_gaps", "body", "anything_else_reply"))
}

// proposeDoc saves edits or body as a change request when asked to, or when the doc's folder requires review of the
// caller; it returns no request when the call is an ordinary save.
func proposeDoc(ctx context.Context, s *Service, in docUpdateIn) (*ChangeRequest, error) {
	// A no_gaps rewrite goes to its own save, which refuses it in a folder that requires review.
	if len(in.Edits) == 0 && in.Body == nil && !in.Propose || in.NoGaps {
		return nil, nil
	}
	review, err := s.ReviewRequired(withViaMCP(ctx), in.ID)
	if err != nil || !review && !in.Propose {
		return nil, err
	}
	edits, rest := in.Edits, in
	rest.ID, rest.Restore, rest.Propose, rest.Edits, rest.Body = "", false, false, nil, nil
	if !reflect.ValueOf(rest).IsZero() {
		return nil, fmt.Errorf("%w: a change request carries edits or body alone; send other fields in another doc_update", apperrs.ErrInvalid)
	}
	if in.Body != nil {
		if len(edits) > 0 {
			return nil, fmt.Errorf("%w: send edits or body, not both", apperrs.ErrInvalid)
		}
		md, err := s.ExportMarkdown(ctx, in.ID)
		if err != nil {
			return nil, err
		}
		edits = []textedit.Edit{{Find: md, Replace: *in.Body}}
	}
	return s.ProposeChange(s.withViaMCPOn(ctx, in.ID), in.ID, edits)
}

// proposed answers a propose with the unchanged doc and the request's id.
func proposed(ctx context.Context, s *Service, id string, c *ChangeRequest, applied []string, err error) (any, error) {
	if err != nil {
		return nil, stepErr(applied, "propose", err)
	}
	d, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	out, err := toDocResult(ctx, s, d)
	out.ChangeRequestID = c.ID
	return out, err
}

// restoreDoc takes the doc out of the trash before anything else changes it, reporting whether its folder was gone.
func restoreDoc(ctx context.Context, s *Service, in docUpdateIn) (bool, error) {
	if !in.Restore {
		return false, nil
	}
	r, err := s.RestoreFromTrash(ctx, in.ID)
	if err != nil {
		return false, err
	}
	return r.FolderGone, nil
}

func restoredStep(in docUpdateIn) []string {
	if in.Restore {
		return []string{"restore"}
	}
	return nil
}

func docDeleteTool(s *Service) mcptool.Tool {
	return mcptool.New("doc_delete", "Delete doc",
		"Moves a doc, locked or archived too, to the trash: hidden everywhere until doc_update restore true brings it back whole, and deleted for good after 30 days. "+
			"doc_list trash true lists it; only a person deletes it for good, from the web or phone app. "+
			"Returns the deleted id.",
		mcptool.Hints{Idempotent: true, Local: true},
		func(ctx context.Context, in docDeleteIn) (any, error) {
			if err := s.Delete(ctx, in.ID); err != nil {
				return nil, err
			}
			return mcptool.Gone(in.ID), nil
		})
}

// updateDoc unlocks before editing and locks after it, so one call can do either around a title or body change.
func updateDoc(ctx context.Context, s *Service, in docUpdateIn) (*Doc, error) {
	if in.NoGaps {
		return writeNoGaps(ctx, s, in)
	}
	d, err := s.Get(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	var applied []string
	if is(in.Locked, false) && d.Locked {
		if d, err = s.Unlock(ctx, in.ID); err != nil {
			return nil, err
		}
		applied = append(applied, "locked")
	}
	if edited := editedFields(in); len(edited) > 0 {
		if d, err = s.UpdateEdited(ctx, in.ID, in.Title, in.Body, in.basedOn); err != nil {
			return nil, stepErr(applied, "title and body", err)
		}
		applied = append(applied, edited...)
	}
	if d, applied, err = placeDoc(ctx, s, in, d, applied); err != nil {
		return nil, err
	}
	if is(in.Locked, true) && !d.Locked {
		if d, err = s.Lock(ctx, in.ID); err != nil {
			return nil, stepErr(applied, "locked", err)
		}
		applied = append(applied, "locked")
	}
	if in.Watch != nil {
		if _, err := s.SetWatching(ctx, in.ID, *in.Watch); err != nil {
			return nil, stepErr(applied, "watch", err)
		}
		applied = append(applied, "watch")
	}
	if err := clarifyDoc(ctx, s, in, applied); err != nil {
		return nil, err
	}
	return d, nil
}

// saveDoc applies edits to the current text and saves; a save landing between the two applies them again to its text.
func saveDoc(ctx context.Context, s *Service, in docUpdateIn) (*Doc, error) {
	apply := updateDoc
	if in.RevertToVersion != nil {
		apply = revertDoc
	}
	for attempt := 1; ; attempt++ {
		edited, err := overlayEdits(ctx, s, in)
		if err != nil {
			return nil, stepErr(restoredStep(in), "edits", err)
		}
		d, err := apply(s.withViaMCPOn(ctx, in.ID), s, edited)
		if err != nil && edited.basedOn != 0 && errors.Is(err, apperrs.ErrConflict) && attempt < editAttempts {
			continue
		}
		if err != nil {
			return nil, stepErr(restoredStep(in), "update", err)
		}
		return d, nil
	}
}

// overlayEdits turns edits into the body they produce, so the save below sees an ordinary body field.
func overlayEdits(ctx context.Context, s *Service, in docUpdateIn) (docUpdateIn, error) {
	if len(in.Edits) == 0 {
		return in, nil
	}
	if in.Body != nil {
		return in, fmt.Errorf("%w: edits change the current body; send edits or body, not both", apperrs.ErrInvalid)
	}
	body, version, err := s.ApplyEdits(ctx, in.ID, in.Edits)
	in.Body, in.basedOn = &body, version
	return in, err
}

// revertDoc restores a version on its own: it replaces the whole text, so a field beside it would be ambiguous.
func revertDoc(ctx context.Context, s *Service, in docUpdateIn) (*Doc, error) {
	id, version := in.ID, *in.RevertToVersion
	in.ID, in.RevertToVersion, in.Restore = "", nil, false
	if !reflect.ValueOf(in).IsZero() {
		return nil, fmt.Errorf("%w: revert_to_version restores that version's whole content; send it alone, then update again", apperrs.ErrInvalid)
	}
	return s.RestoreVersion(ctx, id, version)
}

// writeNoGaps takes a Clarify round's no-gaps rewrite, with the reply to the last Anything else? when it has one.
func writeNoGaps(ctx context.Context, s *Service, in docUpdateIn) (*Doc, error) {
	if in.Body == nil || in.Title != nil || len(in.Questions) > 0 {
		return nil, fmt.Errorf("%w: no_gaps comes with body, the whole rewritten doc, and without title or questions", apperrs.ErrInvalid)
	}
	if in.AnythingElseReply != nil {
		if err := s.PostRound(ctx, in.ID, nil, *in.AnythingElseReply); err != nil {
			return nil, err
		}
	}
	d, err := s.WriteNoGaps(ctx, in.ID, *in.Body)
	if err != nil && in.AnythingElseReply != nil {
		return nil, stepErr([]string{"anything_else_reply"}, "no_gaps", err)
	}
	return d, err
}

// clarifyDoc applies the clarification fields after the doc's own, so a refusal names what was already saved.
func clarifyDoc(ctx context.Context, s *Service, in docUpdateIn, applied []string) error {
	if len(in.Questions) > 0 || in.AnythingElseReply != nil {
		if err := s.PostRound(ctx, in.ID, toQuestions(in.Questions), deref(in.AnythingElseReply, "")); err != nil {
			return stepErr(applied, "questions", err)
		}
		applied = append(applied, "questions")
	}
	for i, a := range in.Answers {
		if err := answer(ctx, s, in.ID, a); err != nil {
			return stepErr(applied, fmt.Sprintf("answer %d of %d (%s)", i+1, len(in.Answers), a.QuestionID), err)
		}
		applied = append(applied, fmt.Sprintf("answer %d", i+1))
	}
	if in.ClarificationClosed == nil {
		return nil
	}
	if !*in.ClarificationClosed {
		return stepErr(applied, "clarification_closed", fmt.Errorf("%w: a closed clarification reopens with a new round; start the doc's Clarify via AI play with play_run", apperrs.ErrInvalid))
	}
	if _, err := s.CloseClarification(ctx, in.ID); err != nil {
		return stepErr(applied, "clarification_closed", err)
	}
	return nil
}

func answer(ctx context.Context, s *Service, docID string, a clarifyAnswerIn) error {
	if a.Clear {
		_, err := s.ClearAnswer(ctx, docID, a.QuestionID)
		return err
	}
	_, err := s.AnswerQuestion(ctx, docID, a.QuestionID, Answer{Selected: a.Selected, Text: a.Text, Skipped: a.Skip})
	return err
}

func toQuestions(in []clarifyQuestionIn) []ClarificationQuestion {
	out := make([]ClarificationQuestion, 0, len(in))
	for _, q := range in {
		options := make([]QuestionOption, 0, len(q.Options))
		for _, o := range q.Options {
			options = append(options, QuestionOption(o))
		}
		out = append(out, ClarificationQuestion{Question: q.Question, Why: q.Why, Options: options, MultiSelect: q.MultiSelect})
	}
	return out
}

// placeDoc applies the folder and archived fields, the ones that change where a doc shows rather than its text.
func placeDoc(ctx context.Context, s *Service, in docUpdateIn, d *Doc, applied []string) (*Doc, []string, error) {
	var err error
	if in.FolderID != nil && *in.FolderID != d.FolderID {
		if d, err = s.MoveToFolder(ctx, in.ID, *in.FolderID); err != nil {
			return nil, applied, stepErr(applied, "folder_id", err)
		}
		applied = append(applied, "folder_id")
	}
	if in.Archived != nil && *in.Archived != d.Archived {
		if d, err = setArchived(ctx, s, in.ID, *in.Archived); err != nil {
			return nil, applied, stepErr(applied, "archived", err)
		}
		applied = append(applied, "archived")
	}
	return d, applied, nil
}

// updatedFields are the fields a successful update applied: every one the call sent, edits counted as body.
func updatedFields(in docUpdateIn) []string {
	in.Restore, in.RevokeShareLink, in.Edits = false, "", nil
	b, _ := json.Marshal(in) //nolint:errcheck // re-encoding a decoded input cannot fail
	var sent map[string]json.RawMessage
	_ = json.Unmarshal(b, &sent) //nolint:errcheck // a struct always marshals to an object
	delete(sent, "id")
	return slices.Sorted(maps.Keys(sent))
}

func editedFields(in docUpdateIn) []string {
	var edited []string
	if in.Title != nil {
		edited = append(edited, "title")
	}
	if in.Body != nil {
		edited = append(edited, "body")
	}
	return edited
}

func is(p *bool, want bool) bool {
	return p != nil && *p == want
}

func setArchived(ctx context.Context, s *Service, id string, archived bool) (*Doc, error) {
	if archived {
		return s.Archive(ctx, id)
	}
	return s.Restore(ctx, id)
}

// stepErr says which fields were already saved when a later step failed, even when err is hidden.
func stepErr(applied []string, step string, err error) error {
	if len(applied) == 0 {
		return err
	}
	return &mcptool.PartialError{Applied: applied, Err: fmt.Errorf("%s: %w", step, err)}
}

func deref[T any](p *T, fallback T) T {
	if p == nil {
		return fallback
	}
	return *p
}

func toDocResult(ctx context.Context, s *Service, d *Doc) (docResult, error) {
	md, err := richtext.ToMarkdown(d.Body)
	if err != nil {
		return docResult{}, fmt.Errorf("render doc %s: %w", d.ID, err)
	}
	ws, err := s.watchersOf(ctx, d.ID)
	if err != nil {
		return docResult{}, err
	}
	watchers := make([]watcherResult, 0, len(ws.Watchers))
	for _, w := range ws.Watchers {
		watchers = append(watchers, watcherResult{UserID: w.UserID, Source: w.Source})
	}
	c, err := s.clarificationOf(ctx, d)
	if err != nil {
		return docResult{}, err
	}
	return docResult{
		ID: d.ID, ProjectID: d.ProjectID, FolderID: d.FolderID, Title: d.Title, Body: md,
		Version: d.Version, Archived: d.Archived, Locked: d.Locked, UpdatedAt: d.UpdatedAt,
		Watchers: watchers, Watching: ws.Watching, Clarification: c,
	}, nil
}
