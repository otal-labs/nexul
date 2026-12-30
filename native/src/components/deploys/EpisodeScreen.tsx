import { LegendList } from "@legendapp/list/react-native";
import { useLocalSearchParams, useRouter } from "expo-router";
import { View } from "react-native";

import { elapsedShort } from "@nexul/client-core/duration";
import { episodeCause, episodeEnd, episodeId, episodeLineText, episodeQuiet, episodeSpan, episodeTitle, type EpisodeLine } from "@nexul/client-core/episode";

import { ActionButton } from "@/components/action/ActionButton";
import { DeployMark } from "@/components/deploys/DeployMark";
import { Dot } from "@/components/Dot";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Row } from "@/components/Row";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenFill, useScreenList } from "@/components/screen/Screen";
import { SectionHead } from "@/components/SectionHead";
import { RecordSkeleton } from "@/components/Skeleton";
import { Button } from "@/components/ui/button";
import { CircleCheck, CircleDot } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
import { useFetchEpisode, useWriteRetrospective, type EpisodeTimeline } from "@/hooks/EpisodeHooks";
import { usePersonNamer } from "@/hooks/PeopleHooks";
import { useFetchStack } from "@/hooks/StackHooks";
import { useOpenTicket } from "@/hooks/useOpenTicket";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { formatCalendarTime, formatMessageTime } from "@/lib/time";
import { cn } from "@/lib/utils";
import { deployTitle } from "@/models/Stack";
import { useClockStore } from "@/stores/clockStore";

const PARTIAL = "Some of this episode is in places you can't open, so it isn't shown.";

// Only the lines that say how it went carry a hue, so the red and green ones are the ones the eye finds.
const lineDot = (line: EpisodeLine, degraded: boolean): string => {
  if (line.kind === "opened") return degraded ? "bg-warning-mark" : "bg-destructive";
  if (line.kind === "recovered") return "bg-success";
  return "bg-faint";
};

const Facts = ({ timeline, name }: { timeline: EpisodeTimeline; name: (id: string | undefined) => string | undefined }) => {
  const router = useRouter();
  const openTicket = useOpenTicket();
  const ack = timeline.episode.acknowledged?.live ? timeline.episode.acknowledged : undefined;
  const now = useClockStore((s) => s.now);
  const { startedAt, endedAt } = episodeSpan(timeline.episode);
  const lasted = elapsedShort(startedAt, endedAt ? Date.parse(endedAt) : now);
  const { ticket, suspect, episode } = timeline;
  return (
    <Well>
      <Row
        inset
        leading={<Dot className={(endedAt && "bg-success") || (episode.degraded ? "bg-warning-mark" : "bg-destructive")} />}
        title={endedAt ? `${episodeEnd(episode)} after ${lasted}` : `Open for ${lasted}`}
        sub={
          <>
            <Text className="text-row text-muted-foreground">
              {endedAt ? `${formatCalendarTime(startedAt, now)} – ${formatCalendarTime(endedAt, now)}` : `since ${formatCalendarTime(startedAt, now)}`}
            </Text>
            {ack && <Text className="text-row text-muted-foreground">{`acknowledged by ${name(ack.by) ?? "someone"}, quiet until ${formatMessageTime(ack.until)}`}</Text>}
          </>
        }
      />
      {ticket && (
        <Row
          inset
          chevron
          role="link"
          aria-label={`Ticket ${ticket.key}`}
          leading={<Icon as={ticket.done ? CircleCheck : CircleDot} className={cn("-mx-1 size-[18px]", ticket.done ? "text-success" : "text-muted-foreground")} />}
          title={ticket.title}
          lines={2}
          sub={`${ticket.key} · ${ticket.done ? "done" : "open"}`}
          onPress={() => openTicket(ticket.id)}
        />
      )}
      {!ticket && <Row inset quiet title="Ticket" trailing={episode.degraded ? "None is opened" : "None you can open"} />}
      {suspect && (
        <Row
          inset
          chevron
          role="link"
          aria-label={`Deploy ${deployTitle(suspect)}`}
          leading={
            <View className="-mx-[5.5px]">
              <DeployMark status={suspect.status} />
            </View>
          }
          title={deployTitle(suspect)}
          sub="The deploy before it"
          onPress={() => router.push(`/deploys/deploy/${suspect.id}`)}
        />
      )}
      {!suspect && <Row inset quiet title="Deploy before it" trailing="None live" />}
    </Well>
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
        <Button variant="outline" onPress={() => router.push(`/more/docs/${docId}`, { withAnchor: true })}>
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
          onPress={() => write.mutate(undefined, { onSuccess: (retro) => router.push(`/more/docs/${retro.doc_id}`, { withAnchor: true }) })}
        >
          <Text>{write.isPending ? "Writing…" : "Write retrospective"}</Text>
        </ActionButton>
      )}
      {write.error && <ErrorDisplay error={write.error} className="px-0" />}
    </View>
  );
};

interface LineRowProps {
  line: EpisodeLine;
  degraded: boolean;
  name: (id: string | undefined) => string | undefined;
  now: number;
}

const LineRow = ({ line, degraded, name, now }: LineRowProps) => {
  const { lead, body } = episodeLineText(line, name);
  return (
    <View className="flex-row gap-3 px-5 py-2.5">
      <Dot className={cn("mt-[7px]", lineDot(line, degraded))} />
      <View className="min-w-0 flex-1">
        <Text className="text-body font-medium tracking-[-0.2px]">{lead}</Text>
        {!!body && <Text className={cn("text-label text-soft-foreground", (line.kind === "deploy" || line.kind === "suspect") && "font-mono text-row")}>{body}</Text>}
        <Text className="text-row text-muted-foreground">{formatCalendarTime(line.at, now)}</Text>
      </View>
    </View>
  );
};

const Story = ({ stackId, episodeId }: { stackId: string; episodeId: string }) => {
  const { progressViewOffset: _pull, ...list } = useScreenList();
  const { data, error, isPending, hasNextPage, isFetchingNextPage, fetchNextPage } = useFetchEpisode(stackId, episodeId);
  const namer = usePersonNamer(useCurrentWorkspaceId());
  const name = (actor: string | undefined) => (actor ? namer(actor) : undefined);
  const now = useClockStore((s) => s.now);
  const first = data?.pages[0];
  // The retrospective goes into the stack's project, so a reader who can't open the stack is offered none, as on the web.
  const { data: stack } = useFetchStack(first?.stack_id);
  const lines = data?.pages.flatMap((p) => p.lines) ?? [];
  const open = first ? !episodeSpan(first.episode).endedAt : false;
  return (
    <>
      {!first && (
        <ScreenFill>
          {isPending && <RecordSkeleton message="Loading the episode" />}
          {error && <ErrorDisplay error={error} notFound="This episode doesn't exist or its stack was deleted." />}
        </ScreenFill>
      )}
      {first && (
        <LegendList
          {...list}
          className="flex-1"
          data={lines}
          keyExtractor={(line) => `${line.kind}/${line.id}`}
          estimatedItemSize={64}
          ListHeaderComponent={
            <>
              <RecordTitle eyebrow={first.stack_name} title={episodeTitle(first.episode, open)} meta={episodeCause(first.episode)} />
              <View className="gap-3.5 px-4 pb-2">
                <Facts timeline={first} name={name} />
                {!open && stack?.project_id && <Retrospective timeline={first} projectId={stack.project_id} />}
                {first.partial && <Text className="px-1 text-label text-muted-foreground">{PARTIAL}</Text>}
              </View>
              <SectionHead>Timeline</SectionHead>
            </>
          }
          ListFooterComponent={
            <>
              {episodeQuiet(first.episode, lines) && (
                <Text className="px-5 py-2 text-label text-muted-foreground">Nothing else yet. Deploys, runs, ticket comments and notices show up here as they happen.</Text>
              )}
              {hasNextPage && (
                <Button variant="outline" className="mx-5 mt-3" disabled={isFetchingNextPage} onPress={() => void fetchNextPage()}>
                  <Text>{isFetchingNextPage ? "Loading…" : "Show older"}</Text>
                </Button>
              )}
            </>
          }
          renderItem={({ item }) => <LineRow line={item} degraded={!!first.episode.degraded} name={name} now={now} />}
        />
      )}
    </>
  );
};

// One outage, error-rate or degraded episode as one story: its state, its ticket and the deploy before it, then what happened, newest first.
export const EpisodeScreen = () => {
  const { id, episodeId } = useLocalSearchParams<{ id: string; episodeId: string }>();
  return (
    <Screen title="Episode">
      <Story stackId={id} episodeId={episodeId} />
    </Screen>
  );
};
