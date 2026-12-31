import { messageTicketBody, messageTicketTitle } from "@nexul/client-core/messageTicket";

import { ProjectDialogHeader } from "@/components/project/ProjectDialogHeader";
import { useFormDialog } from "@/hooks/useFormDialog";
import { useTicketProjects } from "@/hooks/useTicketProjects";
import type { Message } from "@/models/Chat";
import { emptyTicketForm, SaveTicketFormSchema, type SaveTicketFormData } from "@/models/Ticket";
import { loadTicketForm } from "@/utils/loadTicketForm";

// Null while the viewer may file tickets nowhere, so the message offers no Create ticket.
export const useMessageTicketDialog = (): ((message: Message) => Promise<void>) | null => {
  const { open } = useFormDialog();
  const projects = useTicketProjects();
  if (projects.length === 0) return null;
  return async (message) => {
    const { CreateTicketForm } = await loadTicketForm();
    await open<SaveTicketFormData>({
      title: "New ticket",
      schema: SaveTicketFormSchema,
      okLabel: "Create ticket",
      header: <ProjectDialogHeader title="New ticket" projects={projects} />,
      form: <CreateTicketForm defaultProjectId={projects[0]?.id ?? ""} messageId={message.id} />,
      formOptions: { defaultValues: { ...emptyTicketForm(), title: messageTicketTitle(message), body: messageTicketBody(message) } },
    });
  };
};
