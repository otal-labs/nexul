import { useLocalSearchParams, useRouter } from "expo-router";
import { View } from "react-native";

import { BOT_CAP, capNote, type Botwebhook } from "@nexul/client-core/botwebhook";
import { personLabel } from "@nexul/client-core/person";

import { ActionButton } from "@/components/action/ActionButton";
import { BotAvatar } from "@/components/chat/BotAvatar";
import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Row } from "@/components/Row";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenScroll } from "@/components/screen/Screen";
import { Skeleton } from "@/components/Skeleton";
import { Button } from "@/components/ui/button";
import { Bot, Plus } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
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
    <Row
      inset
      chevron={!!onOpen}
      leading={<BotAvatar src={bot.avatar} name={bot.name} />}
      title={bot.name}
      sub={
        <Text className={bot.stopped ? "text-row text-warning" : "text-row text-muted-foreground"}>
          {bot.kind === "email" ? "Email · " : ""}
          {meta}
        </Text>
      }
      onPress={onOpen}
    />
  );
};

// A deleted bot comes back with a new URL or address, so nothing that held the old one posts again.
const DeletedBots = ({ conversationId, full }: { conversationId: string; full: boolean }) => {
  const { data: deleted, error } = useFetchBotwebhooks(conversationId, true);
  const restore = useUpdateBotwebhook();
  if (error) return <ErrorDisplay error={error} />;
  if (!deleted || deleted.length === 0) return null;
  return (
    <Well title="Deleted">
      {deleted.map((bot) => (
        <Row
          key={bot.id}
          inset
          quiet
          leading={<BotAvatar src={bot.avatar} name={bot.name} />}
          title={bot.name}
          trailing={
            <Button
              variant="outline"
              size="sm"
              disabled={full || restore.isPending}
              onPress={() => restore.mutate({ bot, change: { deleted: false } })}
              aria-label={`Restore ${bot.name}`}
            >
              <Text>Restore</Text>
            </Button>
          }
        />
      ))}
      {restore.error && <ErrorDisplay error={restore.error} className="px-4" />}
    </Well>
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
    <Screen title="Bots">
      <ScreenScroll>
        <RecordTitle title="Bots" meta="Outside tools post here through a webhook URL, and mail through an email bot's address." />
        {isPending && <Skeleton message="Loading bots" mark={30} sub rows={4} />}
        {error && <ErrorDisplay error={error} />}
        {bots && bots.length === 0 && <EmptyState size="compact" icon={Bot} title="No bots yet" message="Create one to post here from another tool or by mail." />}
        <View className="gap-3.5 px-4">
          {bots && bots.length > 0 && (
            <Well title="Posting here" trailing={`${bots.length} of ${BOT_CAP}`}>
              {bots.map((bot) => (
                <BotRow key={bot.id} bot={bot} onOpen={editor ? () => open(bot.id) : undefined} />
              ))}
            </Well>
          )}
          {bots && (
            <ActionButton permission="botwebhook:write" verb="create bots" name="New bot" variant="outline" disabled={full} onPress={() => open()}>
              <Icon as={Plus} className="size-[18px]" />
              <Text>New bot</Text>
            </ActionButton>
          )}
          {editor && full && <Text className="px-1 text-row text-muted-foreground">{capNote(kind)}</Text>}
          {editor && <DeletedBots conversationId={id} full={full} />}
        </View>
      </ScreenScroll>
    </Screen>
  );
};
