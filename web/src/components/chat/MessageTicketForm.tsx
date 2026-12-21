import { messageTicketAudience } from "@nexul/client-core/messageTicket";

import { FormInput } from "@/components/FormInput";
import { useFormDialogContext } from "@/components/dialogs/FormDialogContext";
import { FormSelect } from "@/components/ticket/FormSelect";
import { useTicketFromMessage } from "@/hooks/TicketHooks";
import type { Project } from "@/models/Project";
import type { MessageTicketFormData } from "@/models/Ticket";

interface MessageTicketFormProps {
  messageId: string;
  projects: Project[];
}

export const MessageTicketForm = ({ messageId, projects }: MessageTicketFormProps) => {
  const { control, watch, onSubmit } = useFormDialogContext<MessageTicketFormData>();
  const fileMessage = useTicketFromMessage();
  const project = projects.find((p) => p.id === watch("project_id"));

  onSubmit(async (input) => {
    await fileMessage.mutateAsync({ ...input, message_id: messageId });
    return input;
  });

  return (
    <div className="space-y-4">
      <FormInput control={control} name="title" label="Title" autoFocus />
      <div className="space-y-1">
        <FormSelect control={control} name="project_id" label="Project" options={projects.map((p) => ({ value: p.id, label: p.name }))} />
        <p className="text-xs text-muted-foreground">{messageTicketAudience(project?.name)}</p>
      </div>
    </div>
  );
};
