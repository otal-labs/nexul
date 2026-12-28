import { AddCategoryForm } from "@/components/project/AddCategoryForm";
import { useQueryClient } from "@tanstack/react-query";

import { pauseReads } from "@nexul/client-core/pausedReads";

import type { DragMoveAction } from "@/components/board/dragMove";
import { useClearTicketCategory, useMoveTicketToCategory } from "@/hooks/CategoryHooks";
import { getProjectStatusesKey, useReorderStatuses } from "@/hooks/StatusHooks";
import { getTicketKey, getTicketsByProjectKey, ticketChanged, ticketPlaced } from "@/hooks/TicketCache";
import { useUpdateTicketPosition, useUpdateTicketStatus } from "@/hooks/TicketHooks";
import { useCreateTicketDialog } from "@/hooks/useCreateTicketDialog";
import { useFormDialog } from "@/hooks/useFormDialog";
import { SaveCategoryFormSchema, type SaveCategoryFormData } from "@/models/Category";
import type { BoardStatus } from "@/models/Status";
import type { Ticket } from "@/models/Ticket";

// Drops run strictly in sequence: a status change re-appends the ticket server-side, so its position must follow it.
let dropQueue: Promise<unknown> = Promise.resolve();
const enqueueDrop = (step: () => Promise<unknown>) => {
  dropQueue = dropQueue.then(step, step);
  return dropQueue;
};

// A step that failed, or whose endpoint answers with no ticket.
const unanswered = () => Promise.resolve(false);

interface UseBoardActionsArgs {
  projectId?: string | undefined;
}

// Dialog openers and drag-and-drop mutations, grouped so BoardPage stays fetch + render + compose.
export const useBoardActions = ({ projectId }: UseBoardActionsArgs) => {
  const { open } = useFormDialog();
  const openCreateTicketDialog = useCreateTicketDialog(projectId ?? "");
  const client = useQueryClient();
  const updateStatus = useUpdateTicketStatus();
  const moveToCategory = useMoveTicketToCategory();
  const clearCategory = useClearTicketCategory();
  const updatePosition = useUpdateTicketPosition();
  const reorderStatuses = useReorderStatuses();

  const openCreateCategoryDialog = () =>
    open<SaveCategoryFormData>({
      title: "New category",
      schema: SaveCategoryFormSchema,
      okLabel: "Create category",
      form: <AddCategoryForm />,
      formOptions: {
        defaultValues: { project_id: projectId ?? "", name: "", color: "" },
      },
    });

  const moveTicket = async (ticketId: string, status: string) => {
    await updateStatus.mutateAsync({ id: ticketId, status });
  };

  // Create lands in the project's first column, so another column follows up with the same status-move mutation. The
  // dialog can put the ticket in another project, whose columns are its own.
  const addTicketToColumn = async (categoryId: string | null, statusId: string) => {
    const createdId = await openCreateTicketDialog?.({ categoryId: categoryId ?? "" });
    const created = client.getQueryData<Ticket>([getTicketKey, createdId]);
    if (!created || created.project_id !== projectId || created.status === statusId) return;
    // The column can be deleted while the dialog is open; the ticket then stays where it landed.
    const columns = client.getQueryData<BoardStatus[]>([getProjectStatusesKey, projectId]);
    if (columns?.some((column) => column.id === statusId)) await moveTicket(created.id, statusId);
  };

  // Every step is silent and answers how to take it into the cache: all of them at the end, so no order in between ever
  // flashes through. A take that says false leaves the board to be read.
  const runDropAction = async (action: DragMoveAction): Promise<() => Promise<boolean>> => {
    if (action.kind === "status") {
      const saved = await updateStatus.mutateAsync({ id: action.ticketId, status: action.status, silent: true });
      return () => ticketChanged(client, saved).then(() => true);
    }
    if (action.kind === "category" && !action.categoryId) {
      await clearCategory.mutateAsync({ ticketId: action.ticketId, silent: true });
      return unanswered;
    }
    if (action.kind === "category") {
      await moveToCategory.mutateAsync({ ticketId: action.ticketId, categoryId: action.categoryId, silent: true });
      return unanswered;
    }
    const slot = action.order.indexOf(action.ticketId);
    const placed = await updatePosition.mutateAsync({ id: action.ticketId, after: action.order[slot - 1], before: action.order[slot + 1] });
    return () => Promise.resolve(ticketPlaced(client, { ...placed, ticket_id: placed.id }));
  };

  const dropTicket = async (actions: DragMoveAction[]) => {
    await enqueueDrop(async () => {
      const askAgain = await pauseReads(client, { queryKey: [getTicketsByProjectKey, projectId] });
      const takes: (() => Promise<boolean>)[] = [];
      try {
        for (const action of actions) takes.push(await runDropAction(action));
      } catch {
        // The failing step already toasted; the refetch below restores the server's order.
        takes.push(unanswered);
      }
      const followed = await Promise.all(takes.map((take) => take()));
      askAgain();
      // Every ticket a drop moves sits in the dragged one's lists, so refetching those restores the whole order.
      const dragged = actions[0]?.ticketId;
      if (dragged && followed.includes(false)) await ticketChanged(client, dragged);
    });
  };

  const reorderColumns = async (ids: string[]) => {
    if (!projectId) return;
    client.setQueryData<BoardStatus[]>(
      [getProjectStatusesKey, projectId],
      (statuses) => statuses && [...statuses].sort((a, b) => ids.indexOf(a.id) - ids.indexOf(b.id)),
    );
    await reorderStatuses
      .mutateAsync({ project_id: projectId, ids })
      .catch(() => client.invalidateQueries({ queryKey: [getProjectStatusesKey] }));
  };

  return {
    openCreateTicketDialog,
    openCreateCategoryDialog,
    moveTicket,
    addTicketToColumn,
    dropTicket,
    reorderColumns,
  };
};
