import { useFormDialogContext } from "@/components/dialogs/FormDialogContext";
import { FormInput } from "@/components/FormInput";
import { FormSelect } from "@/components/ticket/FormSelect";
import { useSummaryDoc } from "@/hooks/CallNotesHooks";
import type { SummaryDocFormData } from "@/models/CallNotes";
import type { Project } from "@/models/Project";

interface SummaryDocFormProps {
  text: string;
  projects: Project[];
  onMade: (docId: string) => void;
}

export const SummaryDocForm = ({ text, projects, onMade }: SummaryDocFormProps) => {
  const { control, watch, onSubmit } = useFormDialogContext<SummaryDocFormData>();
  const make = useSummaryDoc();
  const project = projects.find((p) => p.id === watch("project_id"));

  onSubmit(async (input) => {
    const doc = await make.mutateAsync({ ...input, body: text });
    onMade(doc.id);
    return input;
  });

  return (
    <div className="space-y-4">
      <FormInput control={control} name="title" label="Title" autoFocus />
      <div className="space-y-1">
        <FormSelect control={control} name="project_id" label="Project" options={projects.map((p) => ({ value: p.id, label: p.name }))} />
        <p className="text-xs text-muted-foreground">Everyone who can open {project?.name ?? "this project"} can read the doc, also people who were not in the call.</p>
      </div>
    </div>
  );
};
