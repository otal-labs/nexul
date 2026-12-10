package tickets

import (
	"context"
	"errors"
	"fmt"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
)

// MCPTools are the ticket tools that need only this domain; the ones showing project names live in internal/mcp/composite.
func MCPTools(s *Service) []mcptool.Tool {
	return []mcptool.Tool{ticketDeleteTool(s), ticketTestReportTool(s), ticketReviewReportTool(s)}
}

// resolve names the tool that finds tickets when the one asked for is missing.
func resolve(ctx context.Context, s *Service, workspace, idOrKey string) (*Ticket, error) {
	t, err := s.Resolve(ctx, workspace, idOrKey)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, fmt.Errorf("%w; ticket_list finds tickets by text or project", err)
	}
	return t, err
}

type ticketDeleteIn struct {
	ID        string `json:"id" jsonschema:"The ticket's id or key, such as REF-102."`
	Workspace string `json:"workspace,omitempty" jsonschema:"Workspace id or slug, when the key is in several of yours."`
}

func ticketDeleteTool(s *Service) mcptool.Tool {
	return mcptool.New("ticket_delete", "Delete ticket",
		"Deletes a ticket for good, with its labels and links; there is no restore. Use it for a mistaken or "+
			"duplicate ticket; to finish or abandon work, move it to a done-stage column with ticket_update "+
			"instead. Returns the deleted ticket's id.",
		mcptool.Hints{Idempotent: true, Local: true},
		func(ctx context.Context, in ticketDeleteIn) (any, error) {
			t, err := resolve(ctx, s, in.Workspace, in.ID)
			if err != nil {
				return nil, err
			}
			if err := s.Delete(WithViaMCP(ctx), t.ID); err != nil {
				return nil, err
			}
			return mcptool.Gone(t.ID), nil
		})
}

type ticketTestReportIn struct {
	ID          string   `json:"id" jsonschema:"The ticket's id or key, such as REF-102."`
	Workspace   string   `json:"workspace,omitempty" jsonschema:"Workspace id or slug, when the key is in several of yours."`
	Outcome     string   `json:"outcome" jsonschema:"pass, fail or label."`
	Label       string   `json:"classification,omitempty" jsonschema:"product_bug, flaky, environment, test_data or infra; only product_bug moves the ticket."`
	ResultID    string   `json:"result_id,omitempty" jsonschema:"For label: a failed result's id from evidence tests."`
	Actual      string   `json:"actual,omitempty" jsonschema:"What happened instead, in markdown. Required when outcome is fail."`
	Steps       string   `json:"steps,omitempty" jsonschema:"Steps to reproduce, in markdown."`
	Expected    string   `json:"expected,omitempty" jsonschema:"What should have happened, in markdown."`
	Screenshots []string `json:"screenshots,omitempty" jsonschema:"Ids of images attached to the ticket, such as att-9; one at least."`
	Traces      []string `json:"traces,omitempty" jsonschema:"Ids of Playwright trace zips on the ticket, linked in the report."`
	Checked     []string `json:"checked,omitempty" jsonschema:"What you checked, one line each."`
}

type testReportResult struct {
	ID       string `json:"id"`
	Outcome  string `json:"outcome"`
	StatusID string `json:"status_id"`
	Tester   string `json:"tester"`
}

func ticketTestReportTool(s *Service) mcptool.Tool {
	return mcptool.New("ticket_test_report", "Report test result",
		"Records the result of testing a ticket against its acceptance criteria, signed as Nexul for you and marked "+
			"Verified by AI; it needs a screenshot unless classified. On pass the ticket moves to the first done-stage column, you become "+
			"its tester when none is set, and the result is posted to its thread. On fail it is posted and the ticket "+
			"moves back to the first progress-stage column; a done ticket is refused, so file a bug found in it with "+
			"ticket_create. Returns the new status_id.",
		mcptool.Hints{Local: true},
		func(ctx context.Context, in ticketTestReportIn) (any, error) {
			t, err := resolve(ctx, s, in.Workspace, in.ID)
			if err != nil {
				return nil, err
			}
			moved, err := reportTest(ctx, s, t.ID, in)
			if err != nil {
				return nil, err
			}
			return testReportResult{ID: moved.ID, Outcome: in.Outcome, StatusID: string(moved.Status), Tester: moved.Tester}, nil
		})
}

func reportTest(ctx context.Context, s *Service, id string, in ticketTestReportIn) (*Ticket, error) {
	report := TestReport{Steps: in.Steps, Expected: in.Expected, Actual: in.Actual, Screenshots: in.Screenshots, Traces: in.Traces, Checked: in.Checked, Classification: in.Label}
	if in.Outcome == "label" {
		return s.ClassifyTest(ctx, id, in.ResultID, in.Label, true)
	}
	if in.Outcome == "pass" {
		return s.TestPass(ctx, id, report, true)
	}
	if in.Outcome == "fail" {
		return s.TestFail(ctx, id, report, true)
	}
	return nil, fmt.Errorf("%w: outcome must be pass, fail or label, got %q", apperrs.ErrInvalid, in.Outcome)
}

type ticketReviewReportIn struct {
	ID      string `json:"id" jsonschema:"The ticket's id or key."`
	HeadSHA string `json:"head_sha" jsonschema:"The head commit the review read, at least 7 characters."`
	Body    string `json:"body" jsonschema:"The review in markdown, its first line the verdict."`
}

func ticketReviewReportTool(s *Service) mcptool.Tool {
	return mcptool.New("ticket_review_report", "Report review",
		"Posts a review as one advisory comment, through Nexul's git connection, on the ticket's open linked pull "+
			"request whose head is head_sha. Refused once the head moved or that head was already reviewed. Returns "+
			"the comment's html_url.",
		mcptool.Hints{Additive: true},
		func(ctx context.Context, in ticketReviewReportIn) (any, error) {
			t, err := resolve(ctx, s, "", in.ID)
			if err != nil {
				return nil, err
			}
			return s.ReviewPR(WithViaMCP(ctx), t.ID, in.HeadSHA, in.Body)
		})
}
