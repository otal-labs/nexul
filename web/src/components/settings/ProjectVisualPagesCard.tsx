
import { ActionButton } from "@/components/action/ActionButton";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsHint } from "@/components/settings/SettingsHint";
import { Textarea } from "@/components/ui/textarea";
import { useRecordForm } from "@/hooks/useRecordForm";
import { useFetchVisualPages, useSetVisualPages } from "@/hooks/VisualCheckHooks";
import { useActionState } from "@/hooks/useActionState";
import { trackSave } from "@/lib/trackSave";
import { pageLines } from "@/models/VisualCheck";

interface ProjectVisualPagesCardProps {
  projectId: string;
}

export const ProjectVisualPagesCard = ({ projectId }: ProjectVisualPagesCardProps) => {
  const action = useActionState({ permission: "projects:write", projectId, verb: "choose the pages to check" });
  const { data: pages } = useFetchVisualPages(projectId, action.state !== "hidden");
  const save = useSetVisualPages(projectId);
  const form = useRecordForm<{ pages: string }>({ values: { pages: (pages ?? []).join("\n") } });
  if (action.state === "hidden") return null;

  const submit = form.handleSubmit(({ pages: text }) => {
    const settle = trackSave(form);
    save.mutate(pageLines(text), { onSuccess: (saved) => settle({ pages: saved.join("\n") }) });
  });

  return (
    <SettingsCard
      id="visual-pages"
      title="Visual checks"
      description="Every ticket gets a Visual tab where these pages are pictured at 768, 1024 and 1440 pixels and compared with the pictures you approved."
      footer={
        <ActionButton permission="projects:write" projectId={projectId} verb="choose the pages to check" size="sm" disabled={!pages || !form.formState.isDirty} loading={save.isPending} onClick={() => void submit()}>
          Save
        </ActionButton>
      }
    >
      <div className="space-y-2">
        <label htmlFor="visual-pages-list" className="text-sm font-medium">
          Pages, one path per line
        </label>
        <SettingsHint>A renamed path starts again without its approved pictures.</SettingsHint>
        <Textarea id="visual-pages-list" {...form.register("pages")} rows={5} className="font-mono" placeholder={"/\n/settings"} disabled={!pages || action.state !== "live"} />
      </div>
    </SettingsCard>
  );
};
