package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/chat"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// automationPicks checks the project, channel or status a run by hand is given through the reads its caller has, so nobody
// points an automation at one they can't see.
func automationPicks(svc *coreServices) automations.InputPicker {
	named := func(ctx context.Context, pick automations.Pick) (bool, error) {
		projectID := pick.ID
		switch pick.Kind {
		case automations.PickChannel:
			c, err := svc.chatSvc.GetConversation(ctx, pick.ID)
			return err == nil && c.Kind == chat.KindChannel && c.WorkspaceID == pick.WorkspaceID, err
		case automations.PickStatus:
			st, err := svc.workspaceSvc.GetStatus(ctx, pick.ID)
			if err != nil || pick.ProjectID != "" && st.ProjectID != pick.ProjectID {
				return false, err
			}
			projectID = st.ProjectID
		}
		p, err := svc.workspaceSvc.Get(ctx, projectID)
		return err == nil && p.WorkspaceID == pick.WorkspaceID, err
	}
	listedBy := map[automations.PickerKind]string{
		automations.PickProject: "project_list", automations.PickChannel: "conversation_list", automations.PickStatus: "project_get",
	}
	return func(ctx context.Context, pick automations.Pick) error {
		ok, err := named(ctx, pick)
		if err != nil && !errors.Is(err, apperrs.ErrNotFound) && !errors.Is(err, apperrs.ErrForbidden) {
			return err
		}
		if !ok {
			return fmt.Errorf("%w: no %s of this workspace that you can see has the id %q; %s lists them", apperrs.ErrInvalid, pick.Kind, pick.ID, listedBy[pick.Kind])
		}
		return nil
	}
}
