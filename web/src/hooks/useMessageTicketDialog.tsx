import { MessageTicketForm } from "@/components/chat/MessageTicketForm";
import { useFormDialog } from "@/hooks/useFormDialog";
import { useTicketProjects } from "@/hooks/useTicketProjects";
import type { Message } from "@/models/Chat";
import { MessageTicketFormSchema, type MessageTicketFormData } from "@/models/Ticket";

// A mail's text sits fenced under a note that nobody checked its sender, with zero-width spaces keeping its links apart.
const messageText = (message: Message) => {
  const fenced = message.via === "email" ? /```text\n([\s\S]*?)\n```/.exec(message.body)?.[1] : undefined;
  return fenced === undefined ? message.body : fenced.replaceAll("\u200b", "");
};

// The title starts as the message's first line, as the server would name it.
const firstLine = (body: string) => (body.trim().split("\n")[0] ?? "").trim().slice(0, 80);

// Null while the viewer may file tickets nowhere, so the message offers no Create ticket.
export const useMessageTicketDialog = (): ((message: Message) => void) | null => {
  const { open } = useFormDialog();
  const projects = useTicketProjects();
  if (projects.length === 0) return null;
  return (message) =>
    void open<MessageTicketFormData>({
      title: "Create ticket",
      description: "The message becomes the ticket's body, with who wrote it and a link back here.",
      schema: MessageTicketFormSchema,
      okLabel: "Create ticket",
      form: <MessageTicketForm messageId={message.id} projects={projects} />,
      formOptions: { defaultValues: { project_id: projects[0]?.id ?? "", title: firstLine(messageText(message)) } },
    });
};
