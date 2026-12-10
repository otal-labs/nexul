import { zodResolver } from "@hookform/resolvers/zod";
import { MessageSquarePlus } from "lucide-react";
import { Controller, useForm } from "react-hook-form";
import { toast } from "sonner";

import { errorMessage } from "@/api/client";
import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { InlineNotice } from "@/components/InlineNotice";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { CopyButton } from "@/components/settings/CopyButton";
import { GatedSaveBar } from "@/components/settings/GatedSaveBar";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsRow, SettingsRows } from "@/components/settings/SettingsRow";
import { SettingsStatus } from "@/components/settings/SettingsStatus";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { useFetchPublishing } from "@/hooks/DocFolderHooks";
import { useArchiveFeedbackRequest, useFetchFeedbackBoard, usePromoteFeedbackRequest, useSaveFeedbackBoard } from "@/hooks/FeedbackBoardHooks";
import { useActionState } from "@/hooks/useActionState";
import { useFlash } from "@/hooks/useFlash";
import {
  FeedbackBoardFormSchema,
  feedbackBoardValues,
  requestStateLabel,
  requestStateTone,
  type FeedbackBoardFormData,
  type FeedbackBoardView,
  type FeedbackRequest,
} from "@/models/FeedbackBoard";

const FORM_ID = "feedback-board-form";
const TITLE = "Feedback board";
const DESCRIPTION = "A public page where anyone posts requests, votes and comments, without signing in. You promote a request to a ticket.";

interface FeedbackBoardSectionProps {
  projectId: string;
}

export const FeedbackBoardSection = ({ projectId }: FeedbackBoardSectionProps) => {
  const view = useFetchFeedbackBoard(projectId);
  return (
    <>
      {view.isPending && (
        <SettingsCard id="feedback-board" title={TITLE} icon={MessageSquarePlus}>
          <LoadingDisplay />
        </SettingsCard>
      )}
      {view.error && (
        <SettingsCard id="feedback-board" title={TITLE} icon={MessageSquarePlus}>
          <ErrorDisplay error={view.error} />
        </SettingsCard>
      )}
      {view.data && <FeedbackBoardBody projectId={projectId} view={view.data} />}
      {view.data?.board && <FeedbackRequestList projectId={projectId} requests={view.data.requests} />}
    </>
  );
};

const FeedbackBoardBody = ({ projectId, view }: { projectId: string; view: FeedbackBoardView }) => {
  const save = useSaveFeedbackBoard(projectId);
  const reach = useFetchPublishing();
  const [saved, flash] = useFlash();
  const disabled = useActionState({ permission: "tickets:publish", projectId }).state !== "live";
  const form = useForm<FeedbackBoardFormData>({
    disabled,
    values: feedbackBoardValues(view),
    resetOptions: { keepDirtyValues: true },
    resolver: zodResolver(FeedbackBoardFormSchema),
  });
  const errors = form.formState.errors;

  const onSubmit = form.handleSubmit(async (data) => {
    try {
      await save.mutateAsync(data);
      form.reset(data);
      flash();
    } catch (err) {
      toast.error(errorMessage(err));
    }
  });

  return (
    <SettingsCard
      id="feedback-board"
      title={TITLE}
      description={DESCRIPTION}
      icon={MessageSquarePlus}
      aside={<SettingsStatus tone={view.board?.public ? "success" : "muted"}>{view.board?.public ? "Public" : "Off"}</SettingsStatus>}
      footer={
        <GatedSaveBar
          permission="tickets:publish"
          projectId={projectId}
          verb="publish the feedback board"
          form={FORM_ID}
          dirty={form.formState.isDirty}
          saving={form.formState.isSubmitting}
          saved={saved}
          onDiscard={() => form.reset()}
        />
      }
    >
      <form id={FORM_ID} onSubmit={onSubmit} className="@container">
        {reach.data?.proxy_untrusted && (
          <InlineNotice tone="warning" title="Set the trusted proxies first">
            This instance sits behind a proxy whose forwarded addresses it doesn't trust, so every visitor shares one address and the board's daily limits. Set NEXUL_TRUSTED_PROXIES to its address before you switch it on.
          </InlineNotice>
        )}
        <SettingsRows>
          <SettingsRow
            label="Public"
            description="Anyone with the address reads it and posts. Turned off, the address stops working at once; on again, it gets a new one."
            htmlFor="feedback-public"
          >
            <Controller
              control={form.control}
              name="public"
              render={({ field }) => <Switch id="feedback-public" checked={field.value} onCheckedChange={field.onChange} disabled={field.disabled} />}
            />
          </SettingsRow>
          {view.board?.url && (
            <SettingsRow label="Address" stacked>
              <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-2">
                <a href={view.board.url} target="_blank" rel="noreferrer" className="min-w-0 font-mono text-xs break-all underline decoration-border underline-offset-4 hover:decoration-current">
                  {view.board.url}
                </a>
                <CopyButton value={view.board.url} label="Copy address" iconOnly variant="ghost" />
              </div>
            </SettingsRow>
          )}
          <SettingsRow label="Title" description={errors.title?.message ?? "The board's heading, such as your product's name."} htmlFor="feedback-title">
            <Input id="feedback-title" className="@[27rem]:w-64" placeholder="Acme ideas" {...form.register("title")} />
          </SettingsRow>
        </SettingsRows>
      </form>
    </SettingsCard>
  );
};

// A stranger wrote every title and body here; a promoted one becomes a ticket that prompts fence and no auto play starts on.
const FeedbackRequestList = ({ projectId, requests }: { projectId: string; requests: FeedbackRequest[] }) => {
  const promote = usePromoteFeedbackRequest(projectId);
  const archive = useArchiveFeedbackRequest(projectId);
  const disabled = useActionState({ permission: "tickets:publish", projectId }).state !== "live";
  return (
    <SettingsCard id="feedback-requests" title="Requests" description="Most voted first; archived ones last and off the public board." icon={MessageSquarePlus}>
      {requests.length === 0 && <EmptyRow>No requests yet.</EmptyRow>}
      {requests.length > 0 && (
        <ul className="divide-y divide-border rounded-md border border-border @container">
          {requests.map((r) => (
            <li key={r.id} data-request={r.id} className="flex flex-col gap-2 px-3 py-2.5 @[30rem]:flex-row @[30rem]:items-start @[30rem]:gap-4">
              <span className="w-12 shrink-0 font-mono text-xs text-muted-foreground tabular-nums">{r.votes} votes</span>
              <div className="min-w-0 flex-1 space-y-1">
                <p className="text-sm break-words">{r.title}</p>
                {r.body && <p className="line-clamp-2 text-xs break-words text-muted-foreground">{r.body}</p>}
                <SettingsStatus tone={r.archived ? "muted" : requestStateTone[r.state]}>
                  {r.archived ? "Archived" : requestStateLabel[r.state]}
                  {r.comments > 0 ? ` · ${r.comments} comments` : ""}
                </SettingsStatus>
              </div>
              <div className="flex shrink-0 gap-2">
                {!r.ticket_id && !r.archived && (
                  <Button size="sm" variant="outline" disabled={disabled || promote.isPending} onClick={() => promote.mutate(r.id)}>
                    Promote
                  </Button>
                )}
                <Button size="sm" variant="ghost" disabled={disabled || archive.isPending} onClick={() => archive.mutate({ id: r.id, archived: !r.archived })}>
                  {r.archived ? "Restore" : "Archive"}
                </Button>
              </div>
            </li>
          ))}
        </ul>
      )}
    </SettingsCard>
  );
};
