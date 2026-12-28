import { zodResolver } from "@hookform/resolvers/zod";
import { useForm } from "react-hook-form";

import { errorMessage } from "@/api/client";
import { BranchDeployRuleReferenceTags } from "@/components/stack/BranchDeployRuleReferenceTags";
import { SettingsHint } from "@/components/settings/SettingsHint";
import { Button } from "@/components/ui/button";
import { FormTextarea } from "@/components/ticket/FormTextarea";
import { formatEnvFile, notAPair, parseEnvFile } from "@/models/EnvFile";
import { RuleOverridesFormSchema, type RuleOverridesFormData } from "@/models/Stack";
import { rebaseEnv } from "@/models/StackEnv";

interface BranchDeployRuleOverridesFormProps {
  overrides: Record<string, string> | undefined;
  saving: boolean;
  onSave: (overrides: Record<string, string>) => Promise<void>;
  onCancel: () => void;
}

export const BranchDeployRuleOverridesForm = ({ overrides, saving, onSave, onCancel }: BranchDeployRuleOverridesFormProps) => {
  const form = useForm<RuleOverridesFormData>({
    defaultValues: { overrides: formatEnvFile(overrides ?? {}) },
    resolver: zodResolver(RuleOverridesFormSchema),
  });

  const onSubmit = async (data: RuleOverridesFormData) => {
    const before = form.formState.defaultValues?.overrides ?? "";
    const typed = parseEnvFile(data.overrides);
    // A saved value of several lines reads as broken lines too; left alone, it is kept as it was.
    const wrong = typed.invalidLines.find((line) => !before.split("\n").includes(data.overrides.split("\n")[line - 1] ?? ""));
    if (wrong !== undefined) return form.setError("overrides", { message: notAPair(wrong) });
    try {
      await onSave(rebaseEnv(parseEnvFile(before).values, typed.values, overrides ?? {}));
    } catch (err) {
      form.setError("overrides", { message: errorMessage(err) });
    }
  };

  return (
    <form
      onSubmit={form.handleSubmit(onSubmit)}
      className="animate-in fade-in-0 slide-in-from-top-1 space-y-3 duration-150 ease-out"
    >
      <FormTextarea
        control={form.control}
        name="overrides"
        label="Overrides"
        placeholder="DATABASE_URL=postgres://qa-db/app"
        rows={3}
        className="bg-background font-mono text-xs"
      />
      <BranchDeployRuleReferenceTags control={form.control} />
      <SettingsHint>
        One KEY=value per line, replacing the base stack&apos;s value for this branch only. Remove a line and the next
        deploy uses the base value again.
      </SettingsHint>
      <div className="flex gap-2">
        <Button type="submit" size="sm" loading={saving}>
          Save overrides
        </Button>
        <Button type="button" size="sm" variant="ghost" onClick={onCancel}>
          Cancel
        </Button>
      </div>
    </form>
  );
};
