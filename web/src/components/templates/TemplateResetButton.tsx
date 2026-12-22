import { ActionButton } from "@/components/action/ActionButton";
import { useResetTemplate } from "@/hooks/TemplateHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import { cn } from "@/lib/utils";
import type { TemplateKind, TemplateLocation } from "@/models/Template";

interface TemplateResetButtonProps {
  kind: TemplateKind;
  templateKey: string;
  at: TemplateLocation;
  onReset: () => void;
  className?: string;
}

// Puts the instance template's text back here, after asking.
export const TemplateResetButton = ({ kind, templateKey, at, onReset, className }: TemplateResetButtonProps) => {
  const reset = useResetTemplate();
  const { open: confirm } = useConfirmationDialog();

  const confirmReset = async () => {
    const ok = await confirm({
      title: "Reset to the instance template?",
      message: "This text is replaced with the instance template's.",
      confirmLabel: "Reset",
    });
    if (ok) reset.mutate({ kind, key: templateKey, at }, { onSuccess: onReset });
  };

  return (
    <ActionButton
      permission="templates:write"
      verb="reset templates"
      type="button"
      variant="link"
      size="sm"
      className={cn("h-auto p-0 text-xs", className)}
      loading={reset.isPending}
      onClick={() => void confirmReset()}
    >
      Reset to instance template
    </ActionButton>
  );
};
