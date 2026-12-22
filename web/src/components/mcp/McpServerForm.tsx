import type { McpServer } from "@nexul/client-core/mcpServers";

import { useFormDialogContext } from "@/components/dialogs/FormDialogContext";
import { FormInput } from "@/components/FormInput";
import type { McpServerInput } from "@/models/McpServer";

interface McpServerFormProps {
  onSave: (input: McpServerInput) => Promise<McpServer>;
}

// A new server's name, address and key; saving asks the server for its tools, so a wrong key is refused here.
export const McpServerForm = ({ onSave }: McpServerFormProps) => {
  const { control, onSubmit } = useFormDialogContext<McpServerInput>();

  onSubmit(async (input) => {
    await onSave(input);
    return input;
  });

  return (
    <div className="space-y-4">
      <div className="space-y-1">
        <FormInput control={control} name="name" id="mcp-name" label="Name" placeholder="sentry" transform={(v) => v.toLowerCase()} autoFocus autoComplete="off" data-1p-ignore />
        <p className="text-xs text-muted-foreground">Runs call its tools as outside_name_tool</p>
      </div>
      <FormInput control={control} name="url" id="mcp-url" label="Address" placeholder="https://mcp.example.com/mcp" autoComplete="off" data-1p-ignore />
      <div className="space-y-1">
        <FormInput control={control} name="key" id="mcp-key" label="Key" type="password" autoComplete="new-password" data-1p-ignore />
        <p className="text-xs text-muted-foreground">Kept in Nexul and never shown again. Leave it empty for a server that asks for none.</p>
      </div>
      <FormInput control={control} name="header" id="mcp-header" label="Header the key goes in" autoComplete="off" />
    </div>
  );
};
