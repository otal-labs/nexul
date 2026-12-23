import { Controller } from "react-hook-form";

import { useFormDialogContext } from "@/components/dialogs/FormDialogContext";
import { FormInput } from "@/components/FormInput";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import type { McpServerFormData } from "@/models/McpServer";

interface McpServerFormProps {
  onSave: (data: McpServerFormData) => Promise<void>;
}

// A new server's name, address and how Nexul gets in. With a key, saving asks the server for its tools, so a wrong one is
// refused here; with a sign-in, saving leaves for the server's own page.
export const McpServerForm = ({ onSave }: McpServerFormProps) => {
  const { control, onSubmit, watch } = useFormDialogContext<McpServerFormData>();
  const auth = watch("auth");

  onSubmit(async (data) => {
    await onSave(data);
    return data;
  });

  return (
    <div className="space-y-4">
      <div className="space-y-1">
        <FormInput control={control} name="name" id="mcp-name" label="Name" placeholder="sentry" transform={(v) => v.toLowerCase()} autoFocus autoComplete="off" data-1p-ignore />
        <p className="text-xs text-muted-foreground">Runs call its tools as outside_name_tool</p>
      </div>
      <FormInput control={control} name="url" id="mcp-url" label="Address" placeholder="https://mcp.example.com/mcp" autoComplete="off" data-1p-ignore />
      <div className="space-y-2">
        <label htmlFor="mcp-auth" className="text-sm font-medium">
          Gets in with
        </label>
        <Controller
          control={control}
          name="auth"
          render={({ field }) => (
            <Select value={field.value} onValueChange={field.onChange}>
              <SelectTrigger id="mcp-auth" aria-label="Gets in with" onBlur={field.onBlur}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="key">A key</SelectItem>
                <SelectItem value="sign_in">A browser sign-in</SelectItem>
              </SelectContent>
            </Select>
          )}
        />
      </div>
      {auth === "key" && (
        <>
          <div className="space-y-1">
            <FormInput control={control} name="key" id="mcp-key" label="Key" type="password" autoComplete="new-password" data-1p-ignore />
            <p className="text-xs text-muted-foreground">Kept in Nexul and never shown again. Leave it empty for a server that asks for none.</p>
          </div>
          <FormInput control={control} name="header" id="mcp-header" label="Header the key goes in" autoComplete="off" />
        </>
      )}
      {auth === "sign_in" && (
        <>
          <p className="text-xs text-pretty text-muted-foreground">You sign in on the server&apos;s own page next, which needs an https address. Every play that ticks it then acts as that account, whoever runs the play.</p>
          <div className="space-y-1">
            <FormInput control={control} name="client_id" id="mcp-client-id" label="Client ID (optional)" autoComplete="off" data-1p-ignore />
            <p className="text-xs break-words text-muted-foreground">Only for a server that has you register an app first. Its redirect URL is {`${window.location.origin}/login/mcp-server`}</p>
          </div>
          <FormInput control={control} name="client_secret" id="mcp-client-secret" label="Client secret (optional)" type="password" autoComplete="new-password" data-1p-ignore />
        </>
      )}
    </div>
  );
};
