package crashintake

import (
	"context"
	"fmt"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
)

// groupResult is a group as the model reads it: its newest event's frames stay on its ticket.
type groupResult struct {
	ID          string     `json:"id"`
	Title       string     `json:"title"`
	Culprit     string     `json:"culprit,omitempty"`
	Level       string     `json:"level"`
	Status      string     `json:"status"`
	Count       int64      `json:"count"`
	FirstSeen   time.Time  `json:"first_seen"`
	LastSeen    time.Time  `json:"last_seen"`
	TicketID    string     `json:"ticket_id,omitempty"`
	Release     string     `json:"release,omitempty"`
	Environment string     `json:"environment,omitempty"`
	FirstDeploy *DeployRef `json:"first_deploy,omitempty"`
	RegressedIn *DeployRef `json:"regressed_in,omitempty"`
}

func toGroupResult(g Group) groupResult {
	return groupResult{ID: g.ID, Title: g.Title, Culprit: g.Culprit, Level: g.Level, Status: g.Status, Count: g.Count,
		FirstSeen: g.FirstSeen, LastSeen: g.LastSeen, TicketID: g.TicketID, Release: g.Latest.Release, Environment: g.Latest.Environment,
		FirstDeploy: g.FirstDeploy, RegressedIn: g.RegressedIn}
}

type groupListIn struct {
	StackID  string `json:"stack_id" jsonschema:"The stack, from stack_list."`
	Archived bool   `json:"archived,omitzero" jsonschema:"true lists archived groups."`
	mcptool.PageArgs
}

type groupListOut struct {
	DSN           string `json:"dsn_url,omitempty"`
	DeploysHidden bool   `json:"deploys_hidden,omitempty"`
	mcptool.Page[groupResult]
}

type trackingOut struct {
	Tracking bool   `json:"tracking"`
	DSN      string `json:"dsn_url,omitempty"`
}

type groupUpdateIn struct {
	ID       string `json:"id,omitempty" jsonschema:"The group, from error_group_list."`
	Status   string `json:"status,omitempty" enum:"open,resolved,archived" jsonschema:"The group's new status."`
	StackID  string `json:"stack_id,omitempty" jsonschema:"The stack, from stack_list."`
	Tracking *bool  `json:"tracking,omitempty" jsonschema:"true gives the stack a DSN."`
}

// MCPTools returns the error tracking tools.
func MCPTools(s *Service) []mcptool.Tool {
	return []mcptool.Tool{groupListTool(s), groupUpdateTool(s)}
}

func groupListTool(s *Service) mcptool.Tool {
	return mcptool.New("error_group_list", "List error groups",
		"Lists a stack's error groups, newest first: exceptions its apps sent, grouped by type and top frame, with counts. "+
			"dsn_url is the DSN a stock Sentry SDK takes, while tracking is on. "+
			"ticket_id is the group's ticket, with its trace.",
		mcptool.Hints{ReadOnly: true, Local: true, MintsCredential: true},
		func(ctx context.Context, in groupListIn) (any, error) {
			w := in.Window()
			t, err := s.Tracking(ctx, in.StackID, in.Archived, w)
			if err != nil {
				return nil, err
			}
			items := make([]groupResult, len(t.Groups))
			for i, g := range t.Groups {
				items[i] = toGroupResult(g)
			}
			return groupListOut{DSN: t.DSN, DeploysHidden: t.DeploysHidden, Page: mcptool.PageOf(items, t.Total, w)}, nil
		})
}

func groupUpdateTool(s *Service) mcptool.Tool {
	return mcptool.New("error_group_update", "Update error group",
		"Sets a group's status with id and status, or switches a stack's tracking with stack_id and tracking. "+
			"Resolved groups still count and reopen if seen after a new deploy. "+
			"tracking false ends the DSN at once; true then issues a new one.",
		mcptool.Hints{Local: true, MintsCredential: true},
		func(ctx context.Context, in groupUpdateIn) (any, error) {
			if in.Tracking != nil {
				t, err := s.SetTracking(ctx, in.StackID, *in.Tracking)
				if err != nil {
					return nil, err
				}
				return trackingOut{Tracking: t.DSN != "", DSN: t.DSN}, nil
			}
			if in.ID == "" {
				return nil, fmt.Errorf("%w: send id with status, or stack_id with tracking", apperrs.ErrInvalid)
			}
			g, err := s.SetGroupStatus(ctx, in.ID, in.Status)
			if err != nil {
				return nil, err
			}
			return toGroupResult(g), nil
		}).With(
		mcptool.Only("tracking", "stack_id"),
		mcptool.Only("status", "id"),
		mcptool.Needs("tracking", "stack_id"),
		mcptool.Needs("status", "id"),
	)
}
