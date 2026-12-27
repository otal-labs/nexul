import { useState } from "react";
import { View } from "react-native";

import {
  FEEDBACK_BOARD_LEAD,
  FEEDBACK_BOARD_MAX_TITLE,
  FEEDBACK_BOARD_PROXY_WARNING,
  FEEDBACK_BOARD_PUBLIC_HINT,
  FEEDBACK_BOARD_TITLE_HINT,
  FEEDBACK_REQUESTS_LEAD,
  keepDaysLabel,
  requestStateLabel,
  type FeedbackBoardView,
  type FeedbackRequest,
} from "@nexul/client-core/feedbackBoard";

import { ActionButton } from "@/components/action/ActionButton";
import { ActionSwitch } from "@/components/action/ActionSwitch";
import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Microheader } from "@/components/Microheader";
import { AddressRow } from "@/components/project/AddressRow";
import { Input } from "@/components/ui/input";
import { Text } from "@/components/ui/text";
import { useArchiveFeedbackRequest, useFetchFeedbackBoard, usePromoteFeedbackRequest, useSaveFeedbackBoard } from "@/hooks/FeedbackBoardHooks";
import { useFetchProxyUntrusted } from "@/hooks/IntakeFormHooks";
import { useActionState } from "@/hooks/useActionState";
import { cn } from "@/lib/utils";

const PUBLISH = { permission: "tickets:publish", verb: "publish the feedback board" } as const;

// The board strangers post to and its requests, with every change the web's settings make.
export const FeedbackBoardSection = ({ projectId }: { projectId: string }) => {
  const { data, error, isPending } = useFetchFeedbackBoard(projectId);
  const publish = useActionState({ ...PUBLISH, projectId });
  const proxyUntrusted = useFetchProxyUntrusted(publish.state === "live").data;
  return (
    <View className="gap-2">
      <Microheader className="px-1">Feedback board</Microheader>
      {isPending && <LoadingDisplay message="Loading the feedback board" />}
      {error && <ErrorDisplay error={error} className="px-0" />}
      {proxyUntrusted && (
        <View className="gap-1 rounded-xl border border-warning bg-card px-4 py-3">
          <Text className="text-row font-medium">{FEEDBACK_BOARD_PROXY_WARNING.title}</Text>
          <Text className="text-row text-muted-foreground">{FEEDBACK_BOARD_PROXY_WARNING.body}</Text>
        </View>
      )}
      {data && <BoardCard view={data} projectId={projectId} canPublish={publish.state === "live"} />}
      {publish.state === "locked" && <Text className="px-1 text-row text-muted-foreground">{publish.reason}</Text>}
      <Text className="px-1 text-row text-muted-foreground">{FEEDBACK_BOARD_LEAD}</Text>
      {data?.board && <Requests projectId={projectId} requests={data.requests} />}
    </View>
  );
};

const BoardCard = ({ view, projectId, canPublish }: { view: FeedbackBoardView; projectId: string; canPublish: boolean }) => {
  const save = useSaveFeedbackBoard(projectId);
  // Emptying the field saves nothing, so it goes back to the saved title and says why.
  const [emptied, setEmptied] = useState(0);
  const title = view.board?.title ?? "";
  const isPublic = view.board?.public ?? false;
  return (
    <View className="gap-2">
      <View className="overflow-hidden rounded-xl border border-border bg-card">
        <View className="gap-1 px-4 py-2.5">
          <View className="min-h-12 flex-row items-center gap-3">
            <Text className="min-w-0 flex-1 text-body">Public</Text>
            <ActionSwitch
              {...PUBLISH}
              projectId={projectId}
              label="Public"
              value={isPublic}
              disabled={save.isPending || !title}
              onValueChange={(on) => save.mutate({ title, public: on })}
            />
          </View>
          <Text className="text-row text-muted-foreground">{title ? FEEDBACK_BOARD_PUBLIC_HINT : "Give the board a title first."}</Text>
        </View>
        {view.board?.url && <AddressRow url={view.board.url} />}
        <View className="gap-2 border-t border-border px-4 py-3">
          <Text className="text-row text-muted-foreground">Title</Text>
          <Input
            key={`${title}-${emptied}`}
            accessibilityLabel="Feedback board title"
            defaultValue={title}
            placeholder="Acme ideas"
            maxLength={FEEDBACK_BOARD_MAX_TITLE}
            editable={canPublish && !save.isPending}
            onEndEditing={(e) => {
              const next = e.nativeEvent.text.trim();
              setEmptied((n) => (next ? 0 : n + 1));
              if (next && next !== title) save.mutate({ title: next, public: isPublic });
            }}
          />
          <Text className={cn("text-row", emptied > 0 ? "text-destructive" : "text-muted-foreground")}>
            {emptied > 0 ? "Give the board a title" : FEEDBACK_BOARD_TITLE_HINT}
          </Text>
        </View>
      </View>
      {view.board && (
        <Text className="px-1 text-row text-muted-foreground">
          {view.board.keep_days ? `Archived requests are deleted after ${keepDaysLabel(view.board.keep_days)}. Change it on the web.` : "Archived requests are kept for good. Change it on the web."}
        </Text>
      )}
      {save.error && <ErrorDisplay error={save.error} className="px-1" />}
    </View>
  );
};

const count = (n: number, one: string) => `${n} ${one}${n === 1 ? "" : "s"}`;

// A stranger wrote every title and body here; a promoted one becomes a ticket that prompts fence and no auto play starts on.
const Requests = ({ projectId, requests }: { projectId: string; requests: FeedbackRequest[] }) => {
  const promote = usePromoteFeedbackRequest(projectId);
  const archive = useArchiveFeedbackRequest(projectId);
  const failed = promote.error ?? archive.error;
  return (
    <View className="gap-2 pt-4">
      <Microheader className="px-1">Requests</Microheader>
      {requests.length === 0 && <EmptyRow message="No requests yet." />}
      {requests.length > 0 && (
        <View className="overflow-hidden rounded-xl border border-border bg-card">
          {requests.map((r, i) => (
            <View key={r.id} className={cn("gap-1 px-4 py-3", i > 0 && "border-t border-border")}>
              <Text className={cn("text-body", r.archived && "text-muted-foreground")}>{r.title}</Text>
              {r.body !== "" && (
                <Text numberOfLines={2} className="text-row text-muted-foreground">
                  {r.body}
                </Text>
              )}
              <Text className="font-mono text-xs text-muted-foreground">
                {[count(r.votes, "vote"), r.archived ? "Archived" : requestStateLabel[r.state], r.comments > 0 && count(r.comments, "comment")].filter(Boolean).join(" · ")}
              </Text>
              <View className="flex-row flex-wrap gap-2 pt-1">
                {!r.ticket_id && !r.archived && (
                  <ActionButton
                    {...PUBLISH}
                    projectId={projectId}
                    name="Promote"
                    aria-label={`Promote ${r.title}`}
                    variant="outline"
                    size="sm"
                    disabled={promote.isPending}
                    onPress={() => promote.mutate(r.id)}
                  >
                    <Text>Promote</Text>
                  </ActionButton>
                )}
                <ActionButton
                  {...PUBLISH}
                  projectId={projectId}
                  name={r.archived ? "Restore" : "Archive"}
                  aria-label={`${r.archived ? "Restore" : "Archive"} ${r.title}`}
                  variant="ghost"
                  size="sm"
                  disabled={archive.isPending}
                  onPress={() => archive.mutate({ id: r.id, archived: !r.archived })}
                >
                  <Text>{r.archived ? "Restore" : "Archive"}</Text>
                </ActionButton>
              </View>
            </View>
          ))}
        </View>
      )}
      {failed && <ErrorDisplay error={failed} className="px-1" />}
      <Text className="px-1 text-row text-muted-foreground">{FEEDBACK_REQUESTS_LEAD}</Text>
    </View>
  );
};
