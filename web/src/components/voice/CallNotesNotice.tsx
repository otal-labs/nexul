import { NotebookPen } from "lucide-react";
import { useEffect, useRef, useSyncExternalStore } from "react";
import { createPortal } from "react-dom";
import type { Room } from "livekit-client";

import { Button } from "@/components/ui/button";
import { useCallConnection, useCallNotes, useOptOutOfCallNotes, useSeenCallNotes, useSwitchCallNotes } from "@/hooks/CallNotesHooks";
import { readersOf, standingText, type RunningCallNotes } from "@/models/CallNotes";
import { useVoiceCallStore } from "@/stores/voiceCallStore";

const SEEN_AGAIN_MS = 3000;
// How far inside the notice's edges the points it is checked at sit, in pixels.
const INSET = 6;

interface CallProps {
  conversationId: string;
  connection: string;
}

// Whether the notice is what the screen shows where it stands: not under a dialog or a full-screen picture, scrolled away,
// or in a page in the background. Asking what is on top at its corners and middle answers for all of those at once.
const isShown = (notice: HTMLElement | null): boolean => {
  if (!notice || document.visibilityState !== "visible") return false;
  const { left, right, top, bottom, width, height } = notice.getBoundingClientRect();
  if (width <= 2 * INSET || height <= 2 * INSET) return false;
  const points: [number, number][] = [
    [left + INSET, top + INSET],
    [right - INSET, top + INSET],
    [left + INSET, bottom - INSET],
    [right - INSET, bottom - INSET],
    [(left + right) / 2, (top + bottom) / 2],
  ];
  // Zoomed in by pinching, the page still counts what is off the screen as in view.
  const view = window.visualViewport;
  const onScreen = ([x, y]: [number, number]) =>
    !view || (x >= view.offsetLeft && x <= view.offsetLeft + view.width && y >= view.offsetTop && y <= view.offsetTop + view.height);
  return points.every((p) => onScreen(p) && notice.contains(document.elementFromPoint(...p)));
};

// Says to the server that this page shows the notice, and only while it does, until the server has it.
const useSaySeen = ({ conversationId, connection }: CallProps, running: RunningCallNotes) => {
  const notice = useRef<HTMLDivElement>(null);
  const { mutate } = useSeenCallNotes(conversationId, connection);
  const unseen = running.standing === "unseen";
  useEffect(() => {
    if (!unseen) return;
    const say = () => {
      if (isShown(notice.current)) mutate(running.transcript_id);
    };
    say();
    document.addEventListener("visibilitychange", say);
    // Nothing announces a dialog closing or a page scrolled back, and the server may hear of a fresh join a moment later.
    const again = setInterval(say, SEEN_AGAIN_MS);
    return () => {
      document.removeEventListener("visibilitychange", say);
      clearInterval(again);
    };
  }, [unseen, mutate, running.transcript_id]);
  return notice;
};

const Notice = ({ running, channelName, ...call }: CallProps & { running: RunningCallNotes; channelName: string }) => {
  const optOut = useOptOutOfCallNotes(call.conversationId, call.connection);
  const switchNotes = useSwitchCallNotes(call.conversationId, call.connection);
  const notice = useSaySeen(call, running);
  return (
    <div
      ref={notice}
      className="animate-in fade-in-0 slide-in-from-top-1 flex flex-wrap items-center gap-x-3 gap-y-2 border-b border-border bg-card px-3 py-2.5 duration-200 ease-out"
    >
      <NotebookPen className="size-4 shrink-0 text-info" aria-hidden />
      <div className="min-w-0 flex-1 basis-80 text-sm">
        <p>
          <span className="font-medium">Call notes are on in {channelName}.</span> {standingText[running.standing]}
        </p>
        <p className="text-muted-foreground">
          Speech goes to <span className="font-mono text-xs break-all">{running.sent_to}</span> to become text, readable by {readersOf(running.readers)} for 90 days. Sound is not kept.
        </p>
        {running.summary_agent && (
          <p className="text-muted-foreground">
            When notes end, the text also goes to {running.started_by_name}&apos;s agent for a summary. It stays in {running.started_by_name}&apos;s agent history, also after 90 days or a delete.
          </p>
        )}
      </div>
      <div className="flex items-center gap-1">
        {running.standing !== "left_out" && (
          <Button size="sm" variant="outline" loading={optOut.isPending} onClick={() => optOut.mutate(undefined)}>
            Leave me out
          </Button>
        )}
        <Button size="sm" variant="ghost" loading={switchNotes.isPending} onClick={() => switchNotes.mutate(false)}>
          Stop notes
        </Button>
      </div>
    </div>
  );
};

const subscribeFullScreen = (changed: () => void) => {
  document.addEventListener("fullscreenchange", changed);
  return () => document.removeEventListener("fullscreenchange", changed);
};
const fullScreenElement = () => document.fullscreenElement ?? null;

const NoticeOfCall = ({ conversationId, channelName, room }: { conversationId: string; channelName: string; room: Room }) => {
  const connection = useCallConnection(room);
  const { data } = useCallNotes(conversationId, connection);
  const fullScreen = useSyncExternalStore(subscribeFullScreen, fullScreenElement);
  // The box is there before the notice, since a screen reader reads out what appears in a status, not one that appears full.
  const notice = (
    <div role="status">
      {data?.running && <Notice conversationId={conversationId} connection={connection} channelName={channelName} running={data.running} />}
    </div>
  );
  // A shared screen in full screen is all the browser shows, so the notice goes in there with it.
  if (fullScreen) return createPortal(<div className="absolute inset-x-0 bottom-0 z-10">{notice}</div>, fullScreen);
  return notice;
};

// On every page while this browser is in a call with notes on, for as long as they are; it cannot be dismissed.
export const CallNotesNotice = () => {
  const conversationId = useVoiceCallStore((s) => s.activeConversationId);
  const channelName = useVoiceCallStore((s) => s.activeChannelName);
  const connected = useVoiceCallStore((s) => s.status === "connected");
  const room = useVoiceCallStore((s) => s.room);
  if (!conversationId || !room || !connected) return null;
  return <NoticeOfCall conversationId={conversationId} channelName={channelName} room={room} />;
};
