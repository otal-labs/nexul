import { zodResolver } from "@hookform/resolvers/zod";
import { ChevronLeft } from "lucide-react";
import { useWatch } from "react-hook-form";

import { parseSenders, type BotKind, type Botwebhook } from "@nexul/client-core/botwebhook";

import { errorMessage } from "@/api/client";
import { BotAvatarControl } from "@/components/botwebhook/BotAvatarControl";
import { BotDetailFooter } from "@/components/botwebhook/BotDetailFooter";
import { BotUrlBlock } from "@/components/botwebhook/BotUrlBlock";
import { FormInput } from "@/components/FormInput";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { useCreateBotwebhook, useFetchBotwebhooks, useUpdateBotwebhook } from "@/hooks/BotwebhookHooks";
import { useRecordForm } from "@/hooks/useRecordForm";
import { trackSave } from "@/lib/trackSave";
import { botFormSchema, type BotFormData } from "@/models/Botwebhook";

// Which bot the section shows in place of its list, "new" for the empty create view, and the line after a URL change.
export interface BotView {
  id: string;
  note?: string;
}

interface BotFormProps {
  conversationId: string;
  /** Undefined is the create view. */
  bot?: Botwebhook | undefined;
  note?: string | undefined;
  onNavigate: (view: BotView | null) => void;
}

export const BotForm = ({ conversationId, bot, note, onNavigate }: BotFormProps) => {
  const { data: bots } = useFetchBotwebhooks(conversationId);
  const create = useCreateBotwebhook(conversationId);
  const update = useUpdateBotwebhook();
  const taken = (bots ?? []).filter((other) => other.id !== bot?.id).map((other) => other.name);
  const form = useRecordForm<BotFormData>({
    values: { name: bot?.name ?? "", avatar: bot?.avatar ?? "", kind: bot?.kind ?? "webhook", senders: (bot?.senders ?? []).join(", ") },
    resolver: zodResolver(botFormSchema(taken)),
    mode: "onChange",
  });
  const name = useWatch({ control: form.control, name: "name" });
  const draftAvatar = useWatch({ control: form.control, name: "avatar" });
  const kind = useWatch({ control: form.control, name: "kind" });
  const senders = parseSenders(useWatch({ control: form.control, name: "senders" }));
  const renamed = !!bot && name.trim() !== bot.name;
  const resent = !!bot && kind === "email" && senders.join() !== (bot.senders ?? []).join();
  const serverError = form.formState.errors.root?.message;

  const onSubmit = async (data: BotFormData) => {
    try {
      if (!bot) {
        const created = await create.mutateAsync({ name: data.name, avatar: data.avatar, kind: data.kind, senders: data.kind === "email" ? senders : [] });
        onNavigate({ id: created.id });
        return;
      }
      const settle = trackSave(form);
      await update.mutateAsync({ bot, change: { ...(renamed && { name: data.name }), ...(resent && { senders }) } });
      settle(data);
    } catch (error) {
      form.setError("root", { message: errorMessage(error) });
    }
  };

  const onAvatar = (avatar: string) => {
    if (!bot) {
      form.setValue("avatar", avatar);
      return;
    }
    update.mutate({ bot, change: { avatar } });
  };

  return (
    <form onSubmit={form.handleSubmit(onSubmit)} className="space-y-4">
      <button
        type="button"
        onClick={() => onNavigate(null)}
        className="-ml-1 flex items-center gap-1 rounded-md px-1 text-sm text-muted-foreground hover:text-foreground"
      >
        <ChevronLeft className="size-4" aria-hidden />
        Bots
      </button>
      <BotAvatarControl avatar={bot ? (bot.avatar ?? "") : draftAvatar} onChange={onAvatar} />
      {!bot && (
        <ToggleGroup
          type="single"
          variant="segmented"
          size="xs"
          aria-label="Posts from"
          value={kind}
          onValueChange={(value) => value && form.setValue("kind", value as BotKind)}
        >
          <ToggleGroupItem value="webhook">Webhook URL</ToggleGroupItem>
          <ToggleGroupItem value="email">Email address</ToggleGroupItem>
        </ToggleGroup>
      )}
      <FormInput control={form.control} name="name" id="bot-name" label="Name" placeholder={kind === "email" ? "Name, such as Vendor mail" : "Name, such as CI"} autoComplete="off" autoFocus={!bot} />
      {kind === "email" && (
        <div className="space-y-1">
          <FormInput control={form.control} name="senders" id="bot-senders" label="Takes mail from" placeholder="alice@example.com, @example.com" autoComplete="off" />
          <p className="text-xs text-muted-foreground">Leave it empty to take mail from anyone who has the address. Other mail is dropped without a reply.</p>
        </div>
      )}
      {bot && <BotUrlBlock bot={bot} note={note} />}
      {bot?.stopped && (
        <p className="flex items-center gap-2 text-sm text-muted-foreground">
          <span className="size-1.5 shrink-0 rounded-full bg-warning-mark" aria-hidden />
          {bot.stopped}
        </p>
      )}
      {serverError && (
        <p role="alert" className="text-xs text-destructive">
          {serverError}
        </p>
      )}
      <BotDetailFooter
        bot={bot}
        submitLabel={bot ? "Save" : "Create bot"}
        showSubmit={!bot || renamed || resent}
        submitting={form.formState.isSubmitting}
        onNavigate={onNavigate}
      />
    </form>
  );
};
