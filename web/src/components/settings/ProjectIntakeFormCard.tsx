import { INTAKE_ADDRESS_HINT, INTAKE_DEFAULT_TITLE, INTAKE_LEAD, INTAKE_PROXY_WARNING, INTAKE_SWITCH, INTAKE_TITLE_HINT } from "@nexul/client-core/intakeForm";

import { InlineNotice } from "@/components/InlineNotice";
import { CopyButton } from "@/components/settings/CopyButton";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsRow, SettingsRows } from "@/components/settings/SettingsRow";
import { SettingsStatus } from "@/components/settings/SettingsStatus";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { useFetchPublishing } from "@/hooks/DocFolderHooks";
import { useFetchIntakeForm, useSaveIntakeForm } from "@/hooks/IntakeFormHooks";
import { useActionState } from "@/hooks/useActionState";
import { useDraftText } from "@/hooks/useDraftText";

interface ProjectIntakeFormCardProps {
  projectId: string;
}

// Turning it off and on makes a new address, so one that leaked stops filing tickets.
export const ProjectIntakeFormCard = ({ projectId }: ProjectIntakeFormCardProps) => {
  const read = useActionState({ permission: "tickets:read", projectId });
  const publish = useActionState({ permission: "tickets:publish", projectId, verb: "publish the intake form" });
  const { data } = useFetchIntakeForm(projectId, read.state === "live");
  const save = useSaveIntakeForm(projectId);
  const reach = useFetchPublishing();
  const title = data?.title || INTAKE_DEFAULT_TITLE;
  const { text, setText, settle } = useDraftText(title);
  // Both ways to save carry the title, and only the newest one's answer comes back here, so either lets go of the draft.
  const send = (next: string, on: boolean) => save.mutate({ title: next, public: on }, { onSuccess: () => settle(text) });
  if (read.state === "hidden") return null;
  const locked = publish.state !== "live" || !data;

  return (
    <SettingsCard
      id="intake-form"
      title="Intake form"
      description={INTAKE_LEAD}
      aside={<SettingsStatus tone={data?.public ? "success" : "muted"}>{data?.public ? "Public" : "Off"}</SettingsStatus>}
    >
      {reach.data?.proxy_untrusted && (
        <InlineNotice tone="warning" title={INTAKE_PROXY_WARNING.title}>
          {INTAKE_PROXY_WARNING.body}
        </InlineNotice>
      )}
      <SettingsRows>
        <SettingsRow label={INTAKE_SWITCH} description={publish.state === "locked" ? publish.reason : undefined} htmlFor="intake-public">
          <Switch id="intake-public" checked={data?.public ?? false} disabled={locked} onCheckedChange={(on) => send(text.trim() || title, on)} />
        </SettingsRow>
        {data?.url && (
          <SettingsRow label="Address" description={INTAKE_ADDRESS_HINT} stacked>
            <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-2">
              <a href={data.url} target="_blank" rel="noreferrer" className="min-w-0 font-mono text-xs break-all underline decoration-border underline-offset-4 hover:decoration-current">
                {data.url}
              </a>
              <CopyButton value={data.url} label="Copy address" iconOnly variant="ghost" />
            </div>
          </SettingsRow>
        )}
        <SettingsRow label="Title" description={INTAKE_TITLE_HINT} htmlFor="intake-title">
          <Input
            id="intake-title"
            className="@[27rem]:w-64"
            value={text}
            onChange={(e) => setText(e.target.value)}
            maxLength={120}
            disabled={locked || save.isPending}
            onBlur={() => {
              const next = text.trim();
              if (next && next !== title) send(next, data?.public ?? false);
            }}
          />
        </SettingsRow>
      </SettingsRows>
    </SettingsCard>
  );
};
