import { useFormDialogContext } from "@/components/dialogs/FormDialogContext";
import { FormInput } from "@/components/FormInput";
import { SettingsHint } from "@/components/settings/SettingsHint";
import { useSetInbound } from "@/hooks/EmailHooks";
import { sendChanges } from "@/lib/changes";
import type { InboundMailFormData } from "@/models/Email";

interface InboundMailFormProps {
  secretSet: boolean;
}

export const InboundMailForm = ({ secretSet }: InboundMailFormProps) => {
  const { control, onSubmit } = useFormDialogContext<InboundMailFormData>();
  const setInbound = useSetInbound();

  onSubmit(async (input, opened) => {
    await sendChanges({ inbound_address: opened.address, inbound_secret: "" }, { inbound_address: input.address, inbound_secret: input.secret }, (changes) =>
      setInbound.mutateAsync(changes));
    return input;
  });

  return (
    <div className="space-y-4">
      <div className="space-y-1.5">
        <FormInput control={control} name="address" id="inbound-address" label="Relay address" type="email" placeholder="tickets@example.com" className="text-base" autoFocus />
        <SettingsHint>Where your relay receives mail. Each project's address adds +a secret part to it.</SettingsHint>
      </div>
      <div className="space-y-1.5">
        <FormInput
          control={control}
          name="secret"
          id="inbound-secret"
          label="Signing secret"
          type="password"
          autoComplete="off"
          data-1p-ignore="true"
          data-lpignore="true"
          data-bwignore="true"
          placeholder={secretSet ? "Stored; leave empty to keep it" : ""}
          className="text-base"
        />
        <SettingsHint>The same secret the relay signs each mail with, 32 characters or more.</SettingsHint>
      </div>
    </div>
  );
};
