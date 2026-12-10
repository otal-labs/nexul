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

const DEFAULT_TITLE = "Report a problem";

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
  if (read.state === "hidden") return null;
  const locked = publish.state !== "live" || !data || save.isPending;
  const title = data?.title || DEFAULT_TITLE;

  return (
    <SettingsCard
      id="intake-form"
      title="Intake form"
      description="A public form anyone with its address can send: title, description, an optional email and up to three images. Each report lands in the backlog as a ticket labelled intake-form."
      aside={<SettingsStatus tone={data?.public ? "success" : "muted"}>{data?.public ? "Public" : "Off"}</SettingsStatus>}
    >
      {reach.data?.proxy_untrusted && (
        <InlineNotice tone="warning" title="Set the trusted proxies first">
          This instance sits behind a proxy whose forwarded addresses it doesn't trust, so every visitor shares one address and the form's limits. Set NEXUL_TRUSTED_PROXIES to its address before you switch it on.
        </InlineNotice>
      )}
      <SettingsRows>
        <SettingsRow label="Take reports" description={publish.state === "locked" ? publish.reason : undefined} htmlFor="intake-public">
          <Switch id="intake-public" checked={data?.public ?? false} disabled={locked} onCheckedChange={(on) => save.mutate({ title, public: on })} />
        </SettingsRow>
        {data?.url && (
          <SettingsRow label="Address" description="Anyone who has it can file a ticket. Turn it off and on for a new one." stacked>
            <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-2">
              <a href={data.url} target="_blank" rel="noreferrer" className="min-w-0 font-mono text-xs break-all underline decoration-border underline-offset-4 hover:decoration-current">
                {data.url}
              </a>
              <CopyButton value={data.url} label="Copy address" iconOnly variant="ghost" />
            </div>
          </SettingsRow>
        )}
        <SettingsRow label="Title" description="The form's heading, the one thing of yours strangers read." htmlFor="intake-title">
          <Input
            key={title}
            id="intake-title"
            className="@[27rem]:w-64"
            defaultValue={title}
            maxLength={120}
            disabled={locked}
            onBlur={(e) => {
              const next = e.currentTarget.value.trim();
              if (next && next !== title) save.mutate({ title: next, public: data?.public ?? false });
            }}
          />
        </SettingsRow>
      </SettingsRows>
    </SettingsCard>
  );
};
