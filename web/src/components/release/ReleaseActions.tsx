import { ArchiveIcon, ArchiveRestoreIcon, CircleCheckIcon, CircleDashedIcon, Ellipsis, FileTextIcon, NotebookPenIcon, PencilIcon, SparklesIcon, Trash2Icon } from "lucide-react";
import { Link } from "react-router";

import { ActionButton } from "@/components/action/ActionButton";
import { ActionMenuItem } from "@/components/action/ActionMenuItem";
import { menuItemClass } from "@/components/MenuItem";
import { isOffered } from "@/components/listpane/rowMenu";
import { DraftNotesButton } from "@/components/release/DraftNotesButton";
import { Button } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { useReleaseNotesPlay } from "@/hooks/PlayHooks";
import { useListReleaseIntoDoc, useUpdateRelease } from "@/hooks/ReleaseHooks";
import { useNotesDrafted } from "@/hooks/TrailHooks";
import { useActionStates } from "@/hooks/useActionState";
import { useConfirmDeleteRelease } from "@/hooks/useConfirmDeleteRelease";
import { useReleaseDialog } from "@/hooks/useReleaseDialog";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { agentPlayPath } from "@/models/Agent";
import type { Release } from "@/models/Release";

interface ReleaseActionsProps {
  release: Release;
}

// Listing writes the tickets into a doc a person writes the notes in; shipping only marks the release, it sends nothing.
export const ReleaseActions = ({ release }: ReleaseActionsProps) => {
  const wsPath = useWorkspacePath();
  const listIntoDoc = useListReleaseIntoDoc();
  const update = useUpdateRelease();
  const openEdit = useReleaseDialog(release.project_id);
  const shipped = release.state === "shipped";
  const projectId = release.project_id;
  const play = useReleaseNotesPlay(projectId);
  const drafted = useNotesDrafted(release.notes_doc_id, (play.runnable ?? play.off)?.id);
  const remove = useConfirmDeleteRelease(release);
  const offered = useActionStates([{ permission: "tickets:write", projectId }, { permission: "tickets:delete", projectId }]).some(isOffered) || !!play.off;

  return (
    <>
      {release.notes_doc_id && (
        <Button variant="outline" size="sm" asChild>
          <Link to={wsPath(`/docs/${release.notes_doc_id}`)}>
            <FileTextIcon />
            {drafted ? "Open notes" : "Open list"}
          </Link>
        </Button>
      )}
      {play.runnable && <DraftNotesButton release={release} play={play.runnable} again={drafted} />}
      {!release.notes_doc_id && !play.runnable && (
        <ActionButton
          permission="tickets:write"
          projectId={projectId}
          verb="list a release into a doc"
          variant="outline"
          size="sm"
          icon={NotebookPenIcon}
          loading={listIntoDoc.isPending}
          onClick={() => listIntoDoc.mutate(release.id)}
        >
          List in a doc
        </ActionButton>
      )}
      <ActionButton
        permission="tickets:write"
        projectId={projectId}
        verb="ship releases"
        size="sm"
        variant={shipped ? "outline" : "default"}
        icon={shipped ? CircleDashedIcon : CircleCheckIcon}
        loading={update.isPending}
        onClick={() => update.mutate({ id: release.id, state: shipped ? "planned" : "shipped" })}
      >
        {shipped ? "Mark planned" : "Mark shipped"}
      </ActionButton>
      {offered && (
        <Popover>
          <PopoverTrigger asChild>
            <Button variant="ghost" size="icon" className="size-8" aria-label="Release actions">
              <Ellipsis className="size-4" />
            </Button>
          </PopoverTrigger>
          <PopoverContent align="end" className="w-48 p-1">
            <ActionMenuItem permission="tickets:write" projectId={projectId} icon={PencilIcon} onSelect={() => void openEdit(release)}>
              Edit
            </ActionMenuItem>
            {(release.notes_doc_id || play.runnable) && (
              <ActionMenuItem permission="tickets:write" projectId={projectId} icon={NotebookPenIcon} onSelect={() => listIntoDoc.mutate(release.id)}>
                {release.notes_doc_id ? "List again" : "List in a doc"}
              </ActionMenuItem>
            )}
            {play.off && (
              <Link to={wsPath(agentPlayPath("doc", play.off.id))} className={menuItemClass}>
                <SparklesIcon />
                Turn on drafted notes
              </Link>
            )}
            <ActionMenuItem
              permission="tickets:write"
              projectId={projectId}
              icon={release.archived ? ArchiveRestoreIcon : ArchiveIcon}
              separated
              onSelect={() => update.mutate({ id: release.id, archived: !release.archived })}
            >
              {release.archived ? "Restore" : "Archive"}
            </ActionMenuItem>
            <ActionMenuItem permission="tickets:delete" projectId={projectId} icon={Trash2Icon} destructive onSelect={() => void remove()}>
              Delete
            </ActionMenuItem>
          </PopoverContent>
        </Popover>
      )}
    </>
  );
};
