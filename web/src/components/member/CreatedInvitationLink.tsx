import { useState } from "react";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { Check, Copy, Mail } from "lucide-react";

import { errorMessage } from "@/api/client";
import { FormInput } from "@/components/FormInput";
import { InlineNotice } from "@/components/InlineNotice";
import { Button } from "@/components/ui/button";
import { useSendInvitation } from "@/hooks/EmailHooks";
import { MailAddressFormSchema, type MailAddressFormData } from "@/models/Email";
import type { CreatedInvitation } from "@/models/Invitation";

interface CreatedInvitationLinkProps {
  invitation: CreatedInvitation;
}

export const CreatedInvitationLink = ({ invitation }: CreatedInvitationLinkProps) => {
  const [copied, setCopied] = useState(false);
  const send = useSendInvitation();
  const form = useForm<MailAddressFormData>({ resolver: zodResolver(MailAddressFormSchema), defaultValues: { to: "" } });

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(invitation.url);
      setCopied(true);
    } catch {
      // The link remains visible for manual copying.
    }
  };

  // The token after # proves this browser holds the link, since the server keeps only its hash.
  const submit = form.handleSubmit(async ({ to }) => {
    const token = invitation.url.slice(invitation.url.indexOf("#") + 1);
    const sent = await send.mutateAsync({ id: invitation.invitation.id, token, email: to }).catch(() => undefined);
    if (sent) form.reset();
  });

  return (
    <div className="space-y-3 rounded-md border bg-muted/30 p-4" role="status">
      <p className="text-sm font-medium">Copy this link now. It won&apos;t be shown again.</p>
      <p className="break-all rounded-md bg-card p-2 font-mono text-xs">{invitation.url}</p>
      <Button type="button" variant="outline" size="sm" onClick={() => void copy()}>{copied ? <Check className="size-4" /> : <Copy className="size-4" />}{copied ? "Copied" : "Copy link"}</Button>
      <form className="flex flex-wrap items-start gap-2" onSubmit={(e) => void submit(e)}>
        <div className="min-w-0 flex-1 basis-56">
          <FormInput control={form.control} name="to" id={`invite-mail-${invitation.invitation.id}`} label="Or mail it to" hideLabel type="email" placeholder="Or mail it to alice@example.com" />
        </div>
        <Button type="submit" variant="outline" size="sm" loading={send.isPending}><Mail className="size-4" />Send</Button>
      </form>
      {send.error != null && <InlineNotice title="Couldn't send the invitation">{errorMessage(send.error)}</InlineNotice>}
    </div>
  );
};
