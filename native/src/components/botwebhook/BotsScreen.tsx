import { Stack, useLocalSearchParams, useRouter } from "expo-router";
import Bot from "lucide-react-native/icons/bot";
import ChevronRight from "lucide-react-native/icons/chevron-right";
import Plus from "lucide-react-native/icons/plus";
import { Pressable, ScrollView, View } from "react-native";

import { BOT_CAP, capNote, type Botwebhook } from "@nexul/client-core/botwebhook";
import { personLabel } from "@nexul/client-core/person";

import { ActionButton } from "@/components/action/ActionButton";
import { BotAvatar } from "@/components/chat/BotAvatar";
import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Microheader } from "@/components/Microheader";
import { Button } from "@/components/ui/button";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useFetchBotwebhooks, useUpdateBotwebhook } from "@/hooks/BotwebhookHooks";
import { useFetchConversations } from "@/hooks/ChatHooks";
import { usePersonLookup } from "@/hooks/PeopleHooks";
import { useActionState } from "@/hooks/useActionState";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { formatRelativeTime } from "@/lib/time";
import { useClockStore } from "@/stores/clockStore";

const activity = (bot: Botwebhook, now: number): string => (bot.last_post_at ? `Last post ${formatRelativeTime(bot.last_post_at, now)}` : "No posts yet");

const BotRow = ({ bot, onOpen }: { bot: Botwebhook; onOpen: (() => void) | undefined }) => {
  const creator = personLabel(usePersonLookup(useCurrentWorkspaceId())(bot.created_by));
  const now = useClockStore((s) => s.now);
  const meta = bot.stopped ?? `${activity(bot, now)} · made by ${creator}`;
  return (
    <Pressable
      role={onOpen ? "button" : undefined}
      disabled={!onOpen}
      onPress={onOpen}
      className="min-h-14 flex-row items-center gap-3 border-t border-border px-4 py-2.5 active:bg-accent"
    >
      <BotAvatar src={bot.avatar} name={bot.name} size={32} />
      <View className="min-w-0 flex-1">
        <Text numberOfLines={1} className="text-row font-medium">
          {bot.name}
        </Text>
        <Text className={bot.stopped ? "text-xs text-warning" : "text-xs text-muted-foreground"}>
          {bot.kind === "email" ? "Email · " : ""}
          {meta}
        </Text>
      </View>
      {onOpen && <Icon as={ChevronRight} size={16} className="text-muted-foreground" />}
    </Pressable>
  );
};

// A deleted bot comes back with a new URL or address, so nothing that held the old one posts again.
const DeletedBots = ({ conversationId, full }: { conversationId: string; full: boolean }) => {
  const { data: deleted, error } = useFetchBotwebhooks(conversationId, true);
  const restore = useUpdateBotwebhook();
  if (error) return <ErrorDisplay error={error} />;
  if (!deleted || deleted.length === 0) return null;
  return (
    <View className="mt-6">
      <Microheader className="px-4 pb-2">Deleted</Microheader>
      {deleted.map((bot) => (
        <View key={bot.id} className="min-h-14 flex-row items-center gap-3 border-t border-border px-4 py-2.5">
          <BotAvatar src={bot.avatar} name={bot.name} size={32} />
          <Text numberOfLines={1} className="min-w-0 flex-1 text-row text-muted-foreground">
            {bot.name}
          </Text>
          <Button
            variant="outline"
            size="sm"
            disabled={full || restore.isPending}
            onPress={() => restore.mutate({ bot, change: { deleted: false } })}
            aria-label={`Restore ${bot.name}`}
          >
            <Text>Restore</Text>
          </Button>
        </View>
      ))}
      {restore.error && <ErrorDisplay error={restore.error} />}
    </View>
  );
};

// The bots that post into one conversation; only an editor opens a bot, creates one, or sees the deleted ones.
export const BotsScreen = () => {
  const { id } = useLocalSearchParams<{ id: string }>();
  const router = useRouter();
  const editor = useActionState({ permission: "botwebhook:write" }).state === "live";
  const { data: bots, error, isPending } = useFetchBotwebhooks(id);
  const { data: conversations } = useFetchConversations(useCurrentWorkspaceId());
  const kind = conversations?.find((c) => c.id === id)?.kind ?? "channel";
  const full = (bots?.length ?? 0) >= BOT_CAP;
  const open = (botId?: string) => router.push({ pathname: "/chat/bot", params: { conversationId: id, ...(botId ? { botId } : {}) } });
  return (
    <ScrollView className="flex-1 bg-background" contentContainerClassName="pb-8">
      <Stack.Screen options={{ title: "Bots" }} />
      <View className="flex-row items-baseline justify-between gap-2 px-4 pt-4">
        <Text className="min-w-0 flex-1 text-sm text-muted-foreground">{"Outside tools post here through a webhook URL, and mail through an email bot's address."}</Text>
        {bots && (
          <Text className="font-mono text-xs text-muted-foreground">
            {bots.length} of {BOT_CAP}
          </Text>
        )}
      </View>
      <View className="mt-4">
        {isPending && <LoadingDisplay message="Loading bots" />}
        {error && <ErrorDisplay error={error} />}
        {bots && bots.length === 0 && <EmptyState size="compact" icon={Bot} title="No bots yet" message="Create one to post here from another tool or by mail." />}
        {bots?.map((bot) => <BotRow key={bot.id} bot={bot} onOpen={editor ? () => open(bot.id) : undefined} />)}
      </View>
      {bots && (
        <View className="gap-2 px-4 pt-4">
          <ActionButton permission="botwebhook:write" verb="create bots" name="New bot" variant="outline" disabled={full} onPress={() => open()}>
            <Icon as={Plus} size={16} className="text-foreground" />
            <Text>New bot</Text>
          </ActionButton>
          {editor && full && <Text className="text-xs text-muted-foreground">{capNote(kind)}</Text>}
        </View>
      )}
      {editor && <DeletedBots conversationId={id} full={full} />}
    </ScrollView>
  );
};
