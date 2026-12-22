import { zodResolver } from "@hookform/resolvers/zod";
import { PlusIcon } from "lucide-react";
import { useEffect, useState } from "react";
import { FormProvider, useFieldArray, useForm } from "react-hook-form";
import { toast } from "sonner";

import { holderNamedBy, isReferenceRefusal } from "@nexul/client-core/secretReference";

import { errorMessage } from "@/api/client";
import { EmptyRow } from "@/components/EmptyRow";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsSaveBar } from "@/components/settings/SettingsSaveBar";
import { settingsListClass } from "@/components/settings/SettingsRow";
import { StackDeployNowButton } from "@/components/stack/StackDeployNowButton";
import { StackEnvironmentHead } from "@/components/stack/StackEnvironmentHead";
import { StackEnvironmentRow } from "@/components/stack/StackEnvironmentRow";
import { Button } from "@/components/ui/button";
import { useUpdateStackEnv } from "@/hooks/StackHooks";
import { useFlash } from "@/hooks/useFlash";
import type { Stack } from "@/models/Stack";
import { envToRows, rebaseEnv, rowsToEnv, StackEnvFormSchema, type StackEnvFormData } from "@/models/StackEnv";

const FORM_ID = "stack-environment-form";

interface StackEnvironmentFormProps {
  stack: Stack;
  image: string | undefined;
}

export const StackEnvironmentForm = ({ stack, image }: StackEnvironmentFormProps) => {
  const updateEnv = useUpdateStackEnv({ quiet: true, inline: true });
  const [revealed, setRevealed] = useState(false);
  const [saved, flash] = useFlash();
  const form = useForm<StackEnvFormData>({
    defaultValues: { rows: envToRows(stack.env) },
    resolver: zodResolver(StackEnvFormSchema),
  });
  const { fields, append, remove } = useFieldArray({ control: form.control, name: "rows" });

  // Not `values`: with keepDirtyValues it matches rows by position, and someone else's new variable shifts them.
  useEffect(() => {
    if (!form.formState.isDirty) form.reset({ rows: envToRows(stack.env) });
  }, [form, stack.env]);

  const onSubmit = async (data: StackEnvFormData) => {
    const sent = JSON.stringify(form.getValues("rows"));
    const opened = rowsToEnv(form.formState.defaultValues?.rows as StackEnvFormData["rows"]);
    const env = rebaseEnv(opened, rowsToEnv(data.rows), stack.env ?? {});
    try {
      await updateEnv.mutateAsync({ ...stack, env });
      const typedSince = form.getValues("rows");
      form.reset({ rows: envToRows(env) });
      if (JSON.stringify(typedSince) !== sent) form.setValue("rows", typedSince, { shouldDirty: true });
      flash();
    } catch (err) {
      // The hook toasts any other error; a refused reference shows under its row, and the edits stay in the form to retry.
      const message = errorMessage(err);
      const holder = holderNamedBy(message, data.rows.map((row) => row.key));
      const index = data.rows.findIndex((row) => row.key === holder);
      if (index >= 0) form.setError(`rows.${index}.value`, { message });
      if (index < 0 && isReferenceRefusal(message)) toast.error(message);
    }
  };

  return (
    <SettingsCard
      id="environment"
      title="Environment"
      description="Saved changes apply on the next deploy. Saving restarts nothing."
      stickyFooter={form.formState.isDirty || form.formState.isSubmitting || saved}
      footer={
        <>
          <SettingsSaveBar
            form={FORM_ID}
            dirty={form.formState.isDirty}
            saving={form.formState.isSubmitting}
            saved={saved}
            onDiscard={() => form.reset({ rows: envToRows(stack.env) })}
          />
          <StackDeployNowButton stack={stack} image={image} disabled={form.formState.isDirty} />
        </>
      }
    >
      <FormProvider {...form}>
        <form id={FORM_ID} onSubmit={form.handleSubmit(onSubmit)} className="space-y-3">
          {fields.length === 0 && <EmptyRow flush>No variables are set.</EmptyRow>}
          {fields.length > 0 && (
            <div>
              <StackEnvironmentHead revealed={revealed} onReveal={setRevealed} />
              <ul className={settingsListClass}>
                {fields.map((field, index) => (
                  <StackEnvironmentRow key={field.id} index={index} revealed={revealed} onRemove={() => remove(index)} />
                ))}
              </ul>
            </div>
          )}
          <Button type="button" variant="ghost" size="sm" onClick={() => append({ key: "", value: "" }, { shouldFocus: true })}>
            <PlusIcon aria-hidden />
            Add variable
          </Button>
        </form>
      </FormProvider>
    </SettingsCard>
  );
};
