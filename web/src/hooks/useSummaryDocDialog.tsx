import { useNavigate } from "react-router";

import { SummaryDocForm } from "@/components/transcript/SummaryDocForm";
import { useFormDialog } from "@/hooks/useFormDialog";
import { useTicketProjects } from "@/hooks/useTicketProjects";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { SummaryDocFormSchema, type SummaryDocFormData } from "@/models/CallNotes";

// Null while the viewer may file tickets nowhere, so the summary offers no Make tickets.
export const useSummaryDocDialog = (): ((text: string) => void) | null => {
  const { open } = useFormDialog();
  const projects = useTicketProjects();
  const navigate = useNavigate();
  const wsPath = useWorkspacePath();
  if (projects.length === 0) return null;
  return (text) =>
    void open<SummaryDocFormData>({
      title: "Make tickets",
      description: "The summary is copied into a doc, where To tickets via AI in its Plays menu splits it into tickets.",
      schema: SummaryDocFormSchema,
      okLabel: "Create doc",
      form: <SummaryDocForm text={text} projects={projects} onMade={(id) => void navigate(wsPath(`/docs/${id}`))} />,
      formOptions: { defaultValues: { project_id: projects[0]?.id ?? "", title: "Call summary" } },
    });
};
