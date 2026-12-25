import { Stack, useLocalSearchParams, useRouter } from "expo-router";
import type { ReactNode } from "react";
import ChevronRight from "lucide-react-native/icons/chevron-right";
import { Pressable, ScrollView, View } from "react-native";
import { useCSSVariable } from "uniwind";

import { elapsedShort } from "@nexul/client-core/duration";
import { episodeCause, episodeEnd, episodeId, episodeLineText, episodeQuiet, episodeSpan, episodeTitle, type EpisodeLine } from "@nexul/client-core/episode";

import { ActionButton } from "@/components/action/ActionButton";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { FactRow } from "@/components/FactRow";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Microheader } from "@/components/Microheader";
import { ScreenHeader } from "@/components/ScreenHeader";
import { SettingsCard } from "@/components/SettingsCard";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { useFetchEpisode, useWriteRetrospective, type EpisodeTimeline } from "@/hooks/EpisodeHooks";
import { usePersonNamer } from "@/hooks/PeopleHooks";
import { useFetchStack } from "@/hooks/StackHooks";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { formatCalendarTime, formatMessageTime } from "@/lib/time";
import { cn } from "@/lib/utils";
import { deployStatusDot, deployTitle } from "@/models/Stack";
import { useClockStore } from "@/stores/clockStore";

const PARTIAL = "Some of this episode is in places you can't open, so it isn't shown.";

// Only the lines that say how it went carry a hue, so the red and green ones are the ones the eye finds.
const lineDot = (line: EpisodeLine, degraded: boolean): string => {
  if (line.kind === "opened") return degraded ? "bg-warning-mark" : "bg-destructive";
  if (line.kind === "recovered") return "bg-success";
  return "bg-muted-foreground/40";
};

const LinkValue = ({ label, onPress, children }: { label: string; onPress: () => void; children: ReactNode }) => {
  const [muted] = useCSSVariable(["--color-muted-foreground"]);
  return (
    <Pressable role="link" accessibilityLabel={label} onPress={onPress} className="min-h-11 min-w-0 shrink flex-row items-center justify-end gap-2 active:opacity-60">
      {children}
      <ChevronRight size={16} color={String(muted)} />
    </Pressable>
  );
};

const Facts = ({ timeline, name }: { timeline: EpisodeTimeline; name: (id: string | undefined) => string | undefined }) => {
  const router = useRouter();
  const ack = timeline.episode.acknowledged?.live ? timeline.episode.acknowledged : undefined;
  const now = useClockStore((s) => s.now);
  const { startedAt, endedAt } = episodeSpan(timeline.episode);
  const lasted = elapsedShort(startedAt, endedAt ? Date.parse(endedAt) : now);
  const { ticket, suspect } = timeline;
  return (
    <SettingsCard>
      <FactRow label="State" first>
        <View className="min-w-0 shrink items-end gap-0.5">
          <View className="flex-row items-start gap-2">
            <View className={cn("mt-2 size-2 rounded-full", endedAt ? "bg-success" : timeline.episode.degraded ? "bg-warning-mark" : "bg-destructive")} />
            <Text className="shrink text-right text-row">{endedAt ? `${episodeEnd(timeline.episode)} after ${lasted}` : `Open for ${lasted}`}</Text>
          </View>
          <Text className="text-right text-micro text-muted-foreground">
            {endedAt ? `${formatCalendarTime(startedAt, now)} – ${formatCalendarTime(endedAt, now)}` : `since ${formatCalendarTime(startedAt, now)}`}
          </Text>
          {ack && (
            <Text className="text-right text-micro text-muted-foreground">{`acknowledged by ${name(ack.by) ?? "someone"}, quiet until ${formatMessageTime(ack.until)}`}</Text>
          )}
        </View>
      </FactRow>
      <FactRow label="Ticket">
        {ticket && (
          <LinkValue label={`Ticket ${ticket.key}`} onPress={() => router.push(`/board/ticket/${ticket.id}`)}>
            <View className="min-w-0 shrink items-end gap-0.5">
              <Text className="font-mono text-row">{ticket.key}</Text>
              <Text numberOfLines={2} className="text-right text-micro text-muted-foreground">
                {`${ticket.title} · ${ticket.done ? "done" : "open"}`}
              </Text>
            </View>
          </LinkValue>
        )}
        {!ticket && <Text className="text-right text-row text-muted-foreground">{timeline.episode.degraded ? "None is opened" : "None you can open"}</Text>}
      </FactRow>
      <FactRow label="Deploy before it">
        {suspect && (
          <LinkValue label={`Deploy ${deployTitle(suspect)}`} onPress={() => router.push(`/deploys/deploy/${suspect.id}`)}>
            <View className={cn("size-2 rounded-full", deployStatusDot(suspect.status))} />
            <Text numberOfLines={1} adjustsFontSizeToFit className="shrink font-mono text-row">
              {deployTitle(suspect)}
            </Text>
          </LinkValue>
        )}
        {!suspect && <Text className="text-row text-muted-foreground">None live</Text>}
      </FactRow>
    </SettingsCard>
  );
};

// A resolved episode's retrospective: open it when the reader may, else write it into a new doc and go there.
const Retrospective = ({ timeline, projectId }: { timeline: EpisodeTimeline; projectId: string }) => {
  const router = useRouter();
  const write = useWriteRetrospective(timeline.stack_id, episodeId(timeline.episode));
  const docId = timeline.retrospective_doc_id;
  return (
    <View className="gap-2">
      {docId && (
        <Button variant="outline" onPress={() => router.push(`/more/docs/${docId}`)}>
          <Text>Open retrospective</Text>
        </Button>
      )}
      {!docId && (
        <ActionButton
          permission="docs:write"
          projectId={projectId}
          verb="write a retrospective"
          name="Write retrospective"
          variant="outline"
          disabled={write.isPending}
          onPress={() => write.mutate(undefined, { onSuccess: (retro) => router.push(`/more/docs/${retro.doc_id}`) })}
        >
          <Text>{write.isPending ? "Writing…" : "Write retrospective"}</Text>
        </ActionButton>
      )}
      {write.error && <ErrorDisplay error={write.error} className="px-0" />}
    </View>
  );
};

const LineRow = ({ line, first, degraded, name }: { line: EpisodeLine; first: boolean; degraded: boolean; name: (id: string | undefined) => string | undefined }) => {
  const now = useClockStore((s) => s.now);
  const { lead, body } = episodeLineText(line, name);
  return (
    <View className={cn("flex-row gap-3 px-4 py-2.5", !first && "border-t border-border")}>
      <View className={cn("mt-1.5 size-2 rounded-full", lineDot(line, degraded))} />
      <View className="min-w-0 flex-1 gap-0.5">
        <Text className="text-row font-medium">{lead}</Text>
        {body ? <Text className={cn("text-row text-muted-foreground", (line.kind === "deploy" || line.kind === "suspect") && "font-mono")}>{body}</Text> : null}
        <Text className="text-micro text-muted-foreground">{formatCalendarTime(line.at, now)}</Text>
      </View>
    </View>
  );
};

// One outage, error-rate or degraded episode as one story: its state, its ticket and the deploy before it, then what happened, newest first.
export const EpisodeScreen = () => {
  const { id, episodeId } = useLocalSearchParams<{ id: string; episodeId: string }>();
  const { data, error, isPending, hasNextPage, isFetchingNextPage, fetchNextPage } = useFetchEpisode(id, episodeId);
  const namer = usePersonNamer(useCurrentWorkspaceId());
  const name = (actor: string | undefined) => (actor ? namer(actor) : undefined);
  const first = data?.pages[0];
  // The retrospective goes into the stack's project, so a reader who can't open the stack is offered none, as on the web.
  const { data: stack } = useFetchStack(first?.stack_id);
  const lines = data?.pages.flatMap((p) => p.lines) ?? [];
  const open = first ? !episodeSpan(first.episode).endedAt : false;

  return (
    <ScrollView className="flex-1 bg-background" contentContainerClassName="pb-8">
      <Stack.Screen options={{ title: "Episode" }} />
      {isPending && <LoadingDisplay message="Loading the episode" />}
      {error && <ErrorDisplay error={error} notFound="This episode doesn't exist or its stack was deleted." />}
      {first && (
        <ScreenHeader
          eyebrow={first.stack_name}
          title={episodeTitle(first.episode, open)}
          meta={<Text className="text-row text-muted-foreground">{episodeCause(first.episode)}</Text>}
          className="pt-2"
        />
      )}
      {first && (
        <View className="gap-6 px-4">
          <Facts timeline={first} name={name} />
          {!open && stack?.project_id && <Retrospective timeline={first} projectId={stack.project_id} />}
          {first.partial && <Text className="px-1 text-row text-muted-foreground">{PARTIAL}</Text>}
          <View className="gap-2">
            <Microheader className="px-1">Timeline</Microheader>
            <View className="overflow-hidden rounded-xl border border-border bg-card">
              {lines.map((line, i) => (
                <LineRow key={`${line.kind}/${line.id}`} line={line} first={i === 0} degraded={!!first.episode.degraded} name={name} />
              ))}
            </View>
            {episodeQuiet(first.episode, lines) && (
              <Text className="px-1 text-row text-muted-foreground">Nothing else yet. Deploys, runs, ticket comments and notices show up here as they happen.</Text>
            )}
            {hasNextPage && (
              <Button variant="outline" disabled={isFetchingNextPage} onPress={() => void fetchNextPage()}>
                <Text>{isFetchingNextPage ? "Loading…" : "Show older"}</Text>
              </Button>
            )}
          </View>
        </View>
      )}
    </ScrollView>
  );
};
