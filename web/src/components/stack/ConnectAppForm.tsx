import { Controller } from "react-hook-form";

import { useFormDialogContext } from "@/components/dialogs/FormDialogContext";
import { FormInput } from "@/components/FormInput";
import { InlineNotice } from "@/components/InlineNotice";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import type { Stack } from "@/models/Stack";
import type { ConnectForm } from "@/models/StackDatabase";

interface ConnectAppFormProps {
  apps: Stack[];
  onSave: (form: ConnectForm) => Promise<unknown>;
}

export const ConnectAppForm = ({ apps, onSave }: ConnectAppFormProps) => {
  const { control, onSubmit, watch } = useFormDialogContext<ConnectForm>();
  const app = apps.find((s) => s.id === watch("stack_id"));
  const taken = !!app && Object.keys(app.env ?? {}).includes(watch("variable").trim());

  onSubmit(async (form) => {
    await onSave(form);
    return form;
  });

  return (
    <div className="space-y-4">
      {apps.length === 0 && <InlineNotice tone="info" title="No other stack of this project runs on this machine" />}
      <div className="space-y-2">
        <label htmlFor="connect-app" className="text-sm font-medium">
          App
        </label>
        <Controller
          control={control}
          name="stack_id"
          render={({ field }) => (
            <Select value={field.value} onValueChange={field.onChange}>
              <SelectTrigger id="connect-app" aria-label="App" onBlur={field.onBlur}>
                <SelectValue placeholder="Pick a stack" />
              </SelectTrigger>
              <SelectContent>
                {apps.map((s) => (
                  <SelectItem key={s.id} value={s.id}>
                    {s.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          )}
        />
      </div>
      <FormInput control={control} name="variable" id="connect-variable" label="Variable" autoComplete="off" spellCheck={false} className="font-mono" />
      {taken && (
        <Controller
          control={control}
          name="replace"
          render={({ field }) => (
            <div className="flex items-center justify-between gap-4">
              <label htmlFor="connect-replace" className="text-sm">
                {`Replace the ${watch("variable").trim()} that ${app?.name} has`}
              </label>
              <Switch id="connect-replace" checked={field.value} onCheckedChange={field.onChange} />
            </div>
          )}
        />
      )}
      <p className="text-sm text-muted-foreground">Branch copies of the app take its environment, so they use this database too unless their rule sets another.</p>
    </div>
  );
};
