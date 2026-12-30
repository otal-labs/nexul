import { useLocalSearchParams, useRouter } from "expo-router";
import { useState } from "react";
import { View } from "react-native";

import { botCredential, isEmailBot, parseSenders, type BotKind, type Botwebhook } from "@nexul/client-core/botwebhook";

import { ActionButton } from "@/components/action/ActionButton";
import { CopyButton } from "@/components/CopyButton";
import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { KeyboardRoom } from "@/components/screen/KeyboardRoom";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenScroll } from "@/components/screen/Screen";
import { Segments, type Segment } from "@/components/Segments";
import { RecordSkeleton } from "@/components/Skeleton";
import { Button } from "@/components/ui/button";
import { Bot } from "@/components/ui/glyphs";
import { Input } from "@/components/ui/input";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
import { useCreateBotwebhook, useDeleteBotwebhook, useFetchBotwebhooks, useUpdateBotwebhook } from "@/hooks/BotwebhookHooks";
import { instanceAddress } from "@/lib/instanceAddress";
import { useSessionStore } from "@/stores/sessionStore";

const SendersField = ({ value, onChange, editable }: { value: string; onChange: (text: string) => void; editable: boolean }) => (
  <View className="gap-1.5">
    <Text className="px-1 text-label font-medium text-muted-foreground">Takes mail from</Text>
    <Input
      value={value}
      onChangeText={onChange}
      placeholder="alice@example.com, @example.com"
      autoCapitalize="none"
      autoCorrect={false}
      keyboardType="email-address"
      editable={editable}
      aria-label="Takes mail from"
    />
    <Text className="px-1 text-row text-muted-foreground">Leave it empty to take mail from anyone who has the address. Other mail is dropped without a reply.</Text>
  </View>
);

const NameField = ({ value, onChange, editable, email }: { value: string; onChange: (text: string) => void; editable: boolean; email: boolean }) => (
  <View className="gap-1.5">
    <Text className="px-1 text-label font-medium text-muted-foreground">Name</Text>
    <Input value={value} onChangeText={onChange} placeholder={email ? "Vendor mail" : "CI"} maxLength={80} editable={editable} aria-label="Name" />
  </View>
);

// The address or URL to hand to the sender, with Copy; a path alone (no instance address set yet) reads against the phone's host.
const Credential = ({ bot }: { bot: Botwebhook }) => {
  const host = useSessionStore((s) => s.host);
  const email = isEmailBot(bot);
  const sent = email ? bot.address : bot.url;
  const value = sent && instanceAddress(sent, host);
  return (
    <Well title={email ? "Mail address" : "Webhook URL"}>
      <View className="gap-2.5 px-4 pb-3">
        {value && (
          <>
            <Text selectable className="font-mono text-row text-soft-foreground">
              {value}
            </Text>
            <View className="self-start">
              <CopyButton key={value} value={value} what="bot address" />
            </View>
          </>
        )}
        {email && !value && <Text className="text-label text-muted-foreground">Inbound mail is off, so this bot has no address. An admin turns it on under Settings, Connectors, Email.</Text>}
        {!!bot.dropped_last_hour && (
          <Text className="text-row text-muted-foreground">
            {bot.dropped_last_hour} {bot.dropped_last_hour === 1 ? "mail" : "mails"} dropped in the last hour
          </Text>
        )}
        {!!bot.files_left_out_last_hour && (
          <Text className="text-row text-muted-foreground">
            {bot.files_left_out_last_hour} mailed {bot.files_left_out_last_hour === 1 ? "file" : "files"} left out in the last hour
          </Text>
        )}
      </View>
    </Well>
  );
};

type Confirming = "regenerate" | "delete" | null;

// Regenerate and Delete each ask first, in place, saying what the old URL or address does from then on.
const DangerActions = ({ bot, onRegenerated, onDeleted }: { bot: Botwebhook; onRegenerated: () => void; onDeleted: () => void }) => {
  const [confirming, setConfirming] = useState<Confirming>(null);
  const update = useUpdateBotwebhook();
  const remove = useDeleteBotwebhook();
  const credential = botCredential(bot);
  const busy = update.isPending || remove.isPending;
  const regenerate = () =>
    update.mutate(
      { bot, change: { regenerate: true } },
      {
        onSuccess: () => {
          setConfirming(null);
          onRegenerated();
        },
      },
    );
  const failure = update.error ?? remove.error;
  return (
    <View className="gap-2">
      {failure && <ErrorDisplay error={failure} className="px-0" />}
      {confirming === null && (
        <View className="flex-row flex-wrap gap-2">
          <Button variant="outline" size="sm" onPress={() => setConfirming("regenerate")}>
            <Text>Regenerate {credential}</Text>
          </Button>
          <ActionButton permission="botwebhook:delete" verb="delete bots" name="Delete bot" variant="outline" size="sm" onPress={() => setConfirming("delete")}>
            <Text className="text-destructive">Delete bot</Text>
          </ActionButton>
        </View>
      )}
      {confirming === "regenerate" && (
        <View className="gap-2">
          <Text className="px-1 text-label text-muted-foreground">
            {isEmailBot(bot) ? "Mail to the old address is dropped without a reply from now on." : "Anything still posting to the old URL gets a 404 until it uses the new one."}
          </Text>
          <View className="flex-row flex-wrap gap-2">
            <Button size="sm" variant="destructive" aria-busy={busy} disabled={busy} onPress={regenerate}>
              <Text>{update.isPending ? "Regenerating…" : `Regenerate ${credential}`}</Text>
            </Button>
            <Button size="sm" variant="outline" disabled={busy} onPress={() => setConfirming(null)}>
              <Text>Keep it</Text>
            </Button>
          </View>
        </View>
      )}
      {confirming === "delete" && (
        <View className="gap-2">
          <Text className="px-1 text-label text-muted-foreground">
            Anything sent to its {credential} is refused. Its messages stay where they were posted, and you can restore it later with a new {credential}.
          </Text>
          <View className="flex-row flex-wrap gap-2">
            <Button size="sm" variant="destructive" aria-busy={busy} disabled={busy} onPress={() => remove.mutate(bot, { onSuccess: onDeleted })}>
              <Text>{remove.isPending ? "Deleting…" : "Delete bot"}</Text>
            </Button>
            <Button size="sm" variant="outline" disabled={busy} onPress={() => setConfirming(null)}>
              <Text>Keep it</Text>
            </Button>
          </View>
        </View>
      )}
    </View>
  );
};

const EditBot = ({ bot }: { bot: Botwebhook }) => {
  const router = useRouter();
  const update = useUpdateBotwebhook();
  const [name, setName] = useState(bot.name);
  const [senders, setSenders] = useState((bot.senders ?? []).join(", "));
  const [note, setNote] = useState<string | null>(null);
  const email = isEmailBot(bot);
  const renamed = name.trim() !== bot.name;
  const parsed = parseSenders(senders);
  const resent = email && parsed.join() !== (bot.senders ?? []).join();
  const save = () =>
    update.mutate(
      { bot, change: { ...(renamed && { name: name.trim() }), ...(resent && { senders: parsed }) } },
      { onSuccess: () => setNote(renamed ? "Renamed." : "Senders saved.") },
    );
  return (
    <View className="gap-5">
      {bot.stopped && <Text className="px-1 text-label text-warning">{bot.stopped}</Text>}
      <Credential bot={bot} />
      {note && (
        <Text role="status" className="px-1 text-label text-muted-foreground">
          {note}
        </Text>
      )}
      <NameField value={name} onChange={setName} editable={!update.isPending} email={email} />
      {email && <SendersField value={senders} onChange={setSenders} editable={!update.isPending} />}
      {update.error && <ErrorDisplay error={update.error} className="px-1" />}
      {(renamed || resent) && (
        <Button size="sm" className="self-start" aria-busy={update.isPending} disabled={update.isPending || name.trim() === ""} onPress={save}>
          <Text>{update.isPending ? "Saving…" : "Save"}</Text>
        </Button>
      )}
      <DangerActions bot={bot} onRegenerated={() => setNote(`New ${botCredential(bot)}. The old one no longer works.`)} onDeleted={() => router.back()} />
    </View>
  );
};

const KINDS: Segment<BotKind>[] = [
  { value: "email", label: "Email address" },
  { value: "webhook", label: "Webhook URL" },
];

const NewBot = ({ conversationId }: { conversationId: string }) => {
  const router = useRouter();
  const create = useCreateBotwebhook(conversationId);
  const [kind, setKind] = useState<BotKind>("email");
  const [name, setName] = useState("");
  const [senders, setSenders] = useState("");
  const email = kind === "email";
  const submit = () =>
    create.mutate(
      { name: name.trim(), kind, senders: email ? parseSenders(senders) : [] },
      { onSuccess: (bot) => router.setParams({ botId: bot.id }) },
    );
  return (
    <Screen
      title="New bot"
      footer={
        <Button size="lg" className="flex-1" aria-busy={create.isPending} disabled={create.isPending || name.trim() === ""} onPress={submit}>
          <Text>{create.isPending ? "Creating…" : "Create bot"}</Text>
        </Button>
      }
    >
      <ScreenScroll>
        <RecordTitle title="New bot" className="pb-2" />
        <Segments label="Posts from" segments={KINDS} value={kind} onChange={setKind} className="pb-3" />
        <View className="gap-5 px-4">
          <NameField value={name} onChange={setName} editable={!create.isPending} email={email} />
          {email && <SendersField value={senders} onChange={setSenders} editable={!create.isPending} />}
          {create.error && <ErrorDisplay error={create.error} className="px-1" />}
        </View>
      </ScreenScroll>
    </Screen>
  );
};

// One bot of a conversation: its address or URL to copy, its name and allow-list, Regenerate and Delete; with no botId, a new one.
export const BotScreen = () => {
  const { conversationId, botId } = useLocalSearchParams<{ conversationId: string; botId?: string }>();
  const { data: bots, error, isPending } = useFetchBotwebhooks(conversationId);
  const bot = botId ? bots?.find((b) => b.id === botId) : undefined;
  return (
    <KeyboardRoom>
      {!botId && <NewBot conversationId={conversationId} />}
      {botId && (
        <Screen title={bot?.name ?? "Bot"}>
          <ScreenScroll>
            {isPending && <RecordSkeleton message="Loading bot" />}
            {error && <ErrorDisplay error={error} />}
            {bots && !bot && <EmptyState size="compact" icon={Bot} title="This bot was deleted" message="Restore it from the conversation's Bots." />}
            {bot && (
              <>
                <RecordTitle title={bot.name} meta={isEmailBot(bot) ? "Posts what is mailed to it" : "Posts what a tool sends it"} />
                <View className="px-4">
                  <EditBot key={bot.id} bot={bot} />
                </View>
              </>
            )}
          </ScreenScroll>
        </Screen>
      )}
    </KeyboardRoom>
  );
};
