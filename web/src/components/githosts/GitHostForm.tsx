import { useFormDialogContext } from "@/components/dialogs/FormDialogContext";
import { FormInput } from "@/components/FormInput";
import { InlineNotice } from "@/components/InlineNotice";
import { FormTextarea } from "@/components/ticket/FormTextarea";
import { sendsInTheClear, type GitHostFormData } from "@/models/GitHost";

interface GitHostFormProps {
  // Editing keeps the address and lets a blank field keep what is stored.
  editing?: boolean;
  onSave: (data: GitHostFormData) => Promise<unknown>;
}

const hint = "text-xs text-muted-foreground";

export const GitHostForm = ({ editing = false, onSave }: GitHostFormProps) => {
  const { control, onSubmit, watch } = useFormDialogContext<GitHostFormData>();
  const keep = editing ? " (leave blank to keep it)" : "";

  onSubmit(async (data) => {
    await onSave(data);
    return data;
  });

  return (
    <div className="space-y-4">
      {!editing && <FormInput control={control} name="address" id="git-host-address" label="Address" placeholder="https://git.example.com" autoFocus autoComplete="off" data-1p-ignore />}
      {!editing && sendsInTheClear(watch("address")) && (
        <InlineNotice tone="warning" title="Not encrypted">
          Over http the token can be read on its way. Use it on your own network only.
        </InlineNotice>
      )}
      <div className="space-y-1.5">
        <FormInput control={control} name="token" id="git-host-token" type="password" label={`Access token${keep}`} autoComplete="off" data-1p-ignore />
        <p className={hint}>
          Of an account made for Nexul, an administrator of the repositories to attach. It needs <span className="font-mono">read:user</span>,{" "}
          <span className="font-mono">write:repository</span> and <span className="font-mono">write:issue</span>.
        </p>
      </div>
      <div className="space-y-1.5">
        <FormInput control={control} name="clone_token" id="git-host-clone-token" type="password" label={`Token for builds${keep || " (optional)"}`} autoComplete="off" data-1p-ignore />
        <p className={hint}>
          Machines clone with this one. Give it <span className="font-mono">read:repository</span> alone; without it they get the token above.
        </p>
      </div>
      <div className="space-y-1.5">
        <FormTextarea control={control} name="ca_cert" id="git-host-ca-cert" label={`Certificate authority${keep || " (optional)"}`} rows={3} className="font-mono text-xs" placeholder="-----BEGIN CERTIFICATE-----" spellCheck={false} />
        <p className={hint}>Only for a host whose certificate this server doesn&apos;t trust already.</p>
      </div>
    </div>
  );
};
