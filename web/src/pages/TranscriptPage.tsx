import { Trash2 } from "lucide-react";
import { useNavigate, useParams } from "react-router";

import { elapsedShort } from "@nexul/client-core/duration";

import { Container } from "@/components/Container";
import { DetailErrorDisplay } from "@/components/DetailErrorDisplay";
import { InlineNotice } from "@/components/InlineNotice";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { PageHeader } from "@/components/PageHeader";
import { ConfirmDestroyButton } from "@/components/settings/ConfirmDestroyButton";
import { TranscriptLines } from "@/components/transcript/TranscriptLines";
import { Button } from "@/components/ui/button";
import { useDeleteTranscript, useTranscript } from "@/hooks/CallNotesHooks";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { transcriptGaps, type TranscriptReading } from "@/models/CallNotes";
import { formatCalendarTime } from "@/utils/TimeUtility";

const KEPT_DAYS = 90;

const metaOf = (t: TranscriptReading): string => {
  const until = new Date(Date.parse(t.started_at) + KEPT_DAYS * 86_400_000).toLocaleDateString();
  const lasted = t.ended_at ? elapsedShort(t.started_at, Date.parse(t.ended_at)) : "still being written";
  return `${formatCalendarTime(t.started_at)} · ${lasted} · kept until ${until}`;
};

const DeleteButton = ({ id }: { id: string }) => {
  const remove = useDeleteTranscript(id);
  const navigate = useNavigate();
  const wsPath = useWorkspacePath();
  return (
    <ConfirmDestroyButton
      icon={Trash2}
      idleLabel="Delete transcript"
      confirmLabel="Delete for everyone"
      labelled
      loading={remove.isPending}
      onConfirm={() => remove.mutate(undefined, { onSuccess: () => void navigate(wsPath("/chat")) })}
    />
  );
};

// What one call said, in the order it was said, with what is missing named above it.
export const TranscriptPage = () => {
  const { transcriptId = "" } = useParams();
  const { data, isPending, error, hasNextPage, isFetchingNextPage, fetchNextPage } = useTranscript(transcriptId);
  const first = data?.pages[0];
  const gaps = first ? transcriptGaps(first) : [];
  return (
    <Container size="page" className="py-8">
      {isPending && <LoadingDisplay />}
      {error && <DetailErrorDisplay error={error} />}
      {first && !error && (
        <div className="space-y-6">
          <PageHeader title="Call transcript" meta={metaOf(first)} actions={first.can_delete && <DeleteButton id={first.id} />} />
          {gaps.length > 0 && <InlineNotice tone="info" title="Not everything is here">{gaps.join(" ")}</InlineNotice>}
          {first.total === 0 && <p className="text-sm text-muted-foreground">Nothing has been written down.</p>}
          <TranscriptLines lines={data.pages.flatMap((page) => page.lines)} />
          {hasNextPage && (
            <Button variant="outline" size="sm" loading={isFetchingNextPage} onClick={() => void fetchNextPage()}>
              Show more
            </Button>
          )}
        </div>
      )}
    </Container>
  );
};
