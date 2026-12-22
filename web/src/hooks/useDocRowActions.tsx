import { useMemo } from "react";
import { useNavigate } from "react-router";

import type { TrailState } from "@nexul/client-core/trail";

import { CloneDocForm } from "@/components/doc/CloneDocForm";
import type { RowMenu } from "@/components/listpane/rowMenu";
import { useFetchDocFolders, useMoveDocAsking } from "@/hooks/DocFolderHooks";
import { useArchiveDoc, useRestoreDoc, useSetDocLocked } from "@/hooks/DocHooks";
import { useDeleteDoc } from "@/hooks/DocTrashHooks";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { useDocPins } from "@/hooks/useDocPins";
import { useFormDialog } from "@/hooks/useFormDialog";
import { usePermissionsDialog } from "@/hooks/usePermissionsDialog";
import { useRowGates } from "@/hooks/useRowGates";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { CloneDocFormSchema, type CloneDocFormData, type DocListItem } from "@/models/Doc";
import { docPath, projectTokenById } from "@/models/Project";
import { folderOptions } from "@/utils/DocFolderTreeUtility";

export type DocRowMenuOf = (doc: DocListItem, selected: boolean) => RowMenu;

/** What the list reads once for all its rows, so a row subscribes to nothing that every row would. */
export interface DocRowsShared {
  menuOf: DocRowMenuOf;
  runStates: Map<string, TrailState | undefined>;
  /** The row's time as text. Worked out by the list, so every row's is right each time the list draws, and one whose text is the same doesn't draw again. */
  agoOf: (doc: DocListItem) => string;
}

const GATED = ["lock", "archive", "moveTo", "onClone", "onDelete"] as const;

// The menus of a project's doc rows, set up once for the whole list and made per row; an action the viewer lacks is locked
// or left out (ADR 0152), and the server still checks the doc itself. Kept until something in a menu changes, since a new
// one draws every row again.
export const useDocRowMenus = (projectId: string): DocRowMenuOf => {
  const navigate = useNavigate();
  const wsPath = useWorkspacePath();
  const { pinnedIds, toggle } = useDocPins();
  const { offered } = useRowGates({
    lock: { permission: "docs:lock", projectId },
    archive: { permission: "docs:write", projectId },
    moveTo: { permission: "docs:write", projectId },
    onClone: { permission: "docs:clone", projectId },
    onDelete: { permission: "docs:delete", projectId },
  });
  const shown = GATED.filter(offered).join(",");
  const { open: openForm } = useFormDialog();
  const { mutateAsync: deleteDoc } = useDeleteDoc();
  const { mutate: setLocked } = useSetDocLocked();
  const { mutate: archiveDoc } = useArchiveDoc();
  const { mutate: restoreDoc } = useRestoreDoc();
  const { data: projects } = useFetchProjects();
  const { data: folders } = useFetchDocFolders(projectId);
  const moveDoc = useMoveDocAsking();
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const openPermissions = usePermissionsDialog();

  return useMemo(() => {
    const offers = new Set(shown.split(","));
    // Every doc of a folder is offered the same places, and a long list names each folder many times.
    const places = new Map((folders ?? []).map(({ id }) => [id, folderOptions(folders ?? [], id)]));

    // The dialog renders outside the router, so the move to the copy happens here once it resolves.
    const clone = async (doc: DocListItem) => {
      const result = await openForm<CloneDocFormData>({
        title: "Clone to…",
        schema: CloneDocFormSchema,
        okLabel: "Clone doc",
        form: <CloneDocForm docId={doc.id} />,
        formOptions: { defaultValues: { project_id: doc.project_id } },
      });
      const cloned = result.data as (CloneDocFormData & { id?: string }) | null;
      if (cloned?.id) void navigate(wsPath(docPath(projectTokenById(projects ?? [], cloned.project_id), cloned.id)));
    };

    // The trash keeps the doc for 30 days and the toast can undo it, so deleting asks nothing first. Awaited, not a
    // callback of mutate: the list shares one mutation, and those only run for its latest call.
    const remove = async (doc: DocListItem, selected: boolean) => {
      const deleted = await deleteDoc({ id: doc.id, projectId: doc.project_id }).then(() => true, () => false);
      if (deleted && selected) void navigate(wsPath("/docs"));
    };

    return (doc, selected) => {
      const entity = { type: "doc" as const, id: doc.id, name: doc.title, workspaceId, projectId: doc.project_id, folderId: doc.folder_id };
      return {
        pin: { pinned: pinnedIds.includes(doc.id), onToggle: () => toggle(doc.id) },
        gates: {
          lock: { permission: "docs:lock", projectId, verb: doc.locked ? "unlock docs" : "lock docs" },
          archive: { permission: "docs:write", projectId, verb: doc.archived ? "restore docs" : "archive docs" },
          moveTo: { permission: "docs:write", projectId, verb: "move docs" },
          onClone: { permission: "docs:clone", projectId },
        },
        deleteGate: { permission: "docs:delete", projectId },
        lock: offers.has("lock") ? { locked: doc.locked, onToggle: () => setLocked({ id: doc.id, locked: !doc.locked }) } : undefined,
        archive: offers.has("archive") ? { archived: doc.archived, onToggle: () => (doc.archived ? restoreDoc : archiveDoc)(doc.id) } : undefined,
        moveTo:
          offers.has("moveTo") && folders && folders.length > 1
            ? { label: "Move to folder", options: places.get(doc.folder_id) ?? folderOptions(folders, doc.folder_id), currentId: doc.folder_id, onMove: (folderId: string) => void moveDoc({ id: doc.id, folderId }) }
            : undefined,
        onClone: offers.has("onClone") ? () => void clone(doc) : undefined,
        permissions: { entity, onOpen: () => void openPermissions(entity) },
        onDelete: offers.has("onDelete") ? () => void remove(doc, selected) : undefined,
      };
    };
  }, [projectId, shown, folders, projects, pinnedIds, toggle, workspaceId, navigate, wsPath, openForm, openPermissions, deleteDoc, setLocked, archiveDoc, restoreDoc, moveDoc]);
};
