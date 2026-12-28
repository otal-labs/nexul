import { zodResolver } from "@hookform/resolvers/zod";
import {
  FEEDBACK_BOARD_KEEP_DAYS,
  FEEDBACK_BOARD_KEEP_HINT,
  FEEDBACK_BOARD_LEAD,
  FEEDBACK_BOARD_MAIL_OFF,
  FEEDBACK_BOARD_PROXY_WARNING,
  FEEDBACK_BOARD_PUBLIC_HINT,
  FEEDBACK_BOARD_SHIP_MAIL_HINT,
  FEEDBACK_BOARD_SIGN_IN_HINT,
  FEEDBACK_BOARD_TITLE_HINT,
  FEEDBACK_REQUESTS_LEAD,
  keepDaysLabel,
  requestStateLabel,
  requestStateTone,
  type FeedbackBoardView,
  type FeedbackRequest,
} from "@nexul/client-core/feedbackBoard";
import { MessageSquarePlus } from "lucide-react";
import { Controller, useWatch } from "react-hook-form";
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
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { useFetchPublishing } from "@/hooks/DocFolderHooks";
import { useArchiveFeedbackRequest, useFetchFeedbackBoard, usePromoteFeedbackRequest, useSaveFeedbackBoard } from "@/hooks/FeedbackBoardHooks";
import { useActionState } from "@/hooks/useActionState";
import { useFlash } from "@/hooks/useFlash";
import { useRecordForm } from "@/hooks/useRecordForm";
import { trackSave } from "@/lib/trackSave";
import { FeedbackBoardFormSchema, feedbackBoardValues, type FeedbackBoardFormData } from "@/models/FeedbackBoard";
import { countLabel } from "@/utils/CountUtility";

const FORM_ID = "feedback-board-form";
const TITLE = "Feedback board";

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
  const form = useRecordForm<FeedbackBoardFormData>({
    disabled,
    values: feedbackBoardValues(view),
    resolver: zodResolver(FeedbackBoardFormSchema),
  });
  const errors = form.formState.errors;
  const signIn = useWatch({ control: form.control, name: "sign_in" });
  // Mail that is off keeps a switch from turning on, never from turning off.
  const mailOff = !view.mail_ready;

  const onSubmit = form.handleSubmit(async (data) => {
    const settle = trackSave(form);
    try {
      await save.mutateAsync(data);
      settle(data);
      flash();
    } catch (err) {
      toast.error(errorMessage(err));
    }
  });

  return (
    <SettingsCard
      id="feedback-board"
      title={TITLE}
      description={FEEDBACK_BOARD_LEAD}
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
          <InlineNotice tone="warning" title={FEEDBACK_BOARD_PROXY_WARNING.title}>
            {FEEDBACK_BOARD_PROXY_WARNING.body}
          </InlineNotice>
        )}
        <SettingsRows>
          <SettingsRow
            label="Public"
            description={FEEDBACK_BOARD_PUBLIC_HINT}
            htmlFor="feedback-public"
          >
            <Controller
              control={form.control}
              name="public"
              render={({ field }) => <Switch id="feedback-public" checked={field.value} onCheckedChange={field.onChange} disabled={field.disabled} />}
            />
          </SettingsRow>
          <SettingsRow label="Sign-in by email link" description={mailOff && !view.board?.sign_in ? FEEDBACK_BOARD_MAIL_OFF : FEEDBACK_BOARD_SIGN_IN_HINT} htmlFor="feedback-sign-in">
            <Controller
              control={form.control}
              name="sign_in"
              render={({ field }) => (
                <Switch
                  id="feedback-sign-in"
                  checked={field.value}
                  onCheckedChange={(on) => {
                    field.onChange(on);
                    if (!on) form.setValue("ship_mail", false, { shouldDirty: true });
                  }}
                  disabled={!!field.disabled || (mailOff && !field.value)}
                />
              )}
            />
          </SettingsRow>
          <SettingsRow label="Mail when a request ships" description={signIn ? FEEDBACK_BOARD_SHIP_MAIL_HINT : "Needs sign-in by email link"} htmlFor="feedback-ship-mail">
            <Controller
              control={form.control}
              name="ship_mail"
              render={({ field }) => (
                <Switch id="feedback-ship-mail" checked={field.value} onCheckedChange={field.onChange} disabled={!!field.disabled || (!field.value && (mailOff || !signIn))} />
              )}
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
          <SettingsRow label="Keep for" description={FEEDBACK_BOARD_KEEP_HINT} htmlFor="feedback-keep">
            <Controller
              control={form.control}
              name="keep_days"
              render={({ field }) => (
                <Select value={String(field.value)} onValueChange={(v) => field.onChange(Number(v))} disabled={field.disabled}>
                  <SelectTrigger id="feedback-keep" className="w-32">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {/* A time set over the API that isn't one of these stays listed while it's the board's. */}
                    {[...new Set([...FEEDBACK_BOARD_KEEP_DAYS, field.value])].map((days) => (
                      <SelectItem key={days} value={String(days)}>
                        {keepDaysLabel(days)}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              )}
            />
          </SettingsRow>
          <SettingsRow label="Title" description={errors.title?.message ?? FEEDBACK_BOARD_TITLE_HINT} htmlFor="feedback-title">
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
    <SettingsCard id="feedback-requests" title="Requests" description={FEEDBACK_REQUESTS_LEAD} icon={MessageSquarePlus}>
      {requests.length === 0 && <EmptyRow>No requests yet.</EmptyRow>}
      {requests.length > 0 && (
        <ul className="divide-y divide-border rounded-md border border-border @container">
          {requests.map((r) => (
            <li key={r.id} data-request={r.id} className="flex flex-col gap-2 px-3 py-2.5 @[30rem]:flex-row @[30rem]:items-start @[30rem]:gap-4">
              <span className="w-12 shrink-0 font-mono text-xs text-muted-foreground tabular-nums">{r.votes} {r.votes === 1 ? "vote" : "votes"}</span>
              <div className="min-w-0 flex-1 space-y-1">
                <p className="text-sm break-words">{r.title}</p>
                {r.body && <p className="line-clamp-2 text-xs break-words text-muted-foreground">{r.body}</p>}
                <SettingsStatus tone={r.archived ? "muted" : requestStateTone[r.state]}>
                  {r.archived ? "Archived" : requestStateLabel[r.state]}
                  {r.comments > 0 ? ` · ${countLabel(r.comments, "comment")}` : ""}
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
