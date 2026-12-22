import { TemplateBodyField } from "@/components/templates/TemplateBodyField";
import { TextBehindNotice } from "@/components/TextBehindNotice";
import { Button } from "@/components/ui/button";
import { useResetInstanceTemplate, useSaveInstanceTemplate } from "@/hooks/TemplateHooks";
import { useCloneTemplateDialog } from "@/hooks/useCloneTemplateDialog";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import { useDraftText } from "@/hooks/useDraftText";
import { BELOW_SCOPE, INSTANCE, type Template } from "@/models/Template";

interface InstanceTemplateEditorProps {
  template: Template;
  // Called once the save lands, so a new template's form can close instead of offering to add it twice.
  onSaved?: () => void;
}

export const InstanceTemplateEditor = ({ template, onSaved }: InstanceTemplateEditorProps) => {
  const { text: body, setText: setBody, dirty, behind, discard, settle } = useDraftText(template.body);
  const save = useSaveInstanceTemplate();
  const reset = useResetInstanceTemplate();
  const openClone = useCloneTemplateDialog();
  const { open: confirm } = useConfirmationDialog();
  const { kind, key, name } = template;

  const onReset = async () => {
    const ok = await confirm({
      title: "Reset to the default?",
      message: `The instance's ${name} template goes back to the text Nexul ships with.`,
      confirmLabel: "Reset",
    });
    if (ok) reset.mutate({ kind, key }, { onSuccess: () => settle(body) });
  };

  return (
    <div className="animate-in space-y-3 pt-3 fade-in-0 slide-in-from-top-1 duration-200 ease-out">
      <TemplateBodyField
        kind={kind}
        id={`instance-template-${kind}-${key}`}
        value={body}
        onChange={setBody}
        questionCount={template.questions?.length ?? 0}
        error={save.error}
      />
      {behind && <TextBehindNotice onLoadTheirs={discard} />}
      <div className="flex flex-wrap items-center justify-end gap-2">
        {BELOW_SCOPE[kind] && (
          <Button type="button" variant="ghost" size="sm" onClick={() => void openClone({ kind, key, name, from: INSTANCE })}>
            Clone to…
          </Button>
        )}
        {!template.added && (
          <Button type="button" variant="ghost" size="sm" disabled={!template.edited} loading={reset.isPending} onClick={() => void onReset()}>
            Reset to default
          </Button>
        )}
        <Button
          type="button"
          size="sm"
          disabled={!dirty}
          loading={save.isPending}
          onClick={() =>
            save.mutate({ kind, key, body }, {
              onSuccess: () => {
                settle(body);
                onSaved?.();
              },
            })
          }
        >
          Save
        </Button>
      </div>
    </div>
  );
};
