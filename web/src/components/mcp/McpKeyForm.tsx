import { useFormDialogContext } from "@/components/dialogs/FormDialogContext";
import { FormInput } from "@/components/FormInput";

export const McpKeyForm = ({ onSave }: { onSave: (key: string) => Promise<unknown> }) => {
  const { control, onSubmit } = useFormDialogContext<{ key: string }>();

  onSubmit(async (data) => {
    await onSave(data.key);
    return data;
  });

  return <FormInput control={control} name="key" id="mcp-new-key" label="New key" type="password" autoFocus autoComplete="new-password" data-1p-ignore />;
};
