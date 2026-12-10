import { CopyButton } from "@/components/settings/CopyButton";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsStatus } from "@/components/settings/SettingsStatus";
import { SettingsRow, SettingsRows } from "@/components/settings/SettingsRow";
import { Switch } from "@/components/ui/switch";
import { useFetchProjectMailAddress, useSetProjectMailAddress } from "@/hooks/EmailHooks";
import { useActionState } from "@/hooks/useActionState";

interface ProjectMailCardProps {
  projectId: string;
}

// Turning it off and on makes a new address, so one that leaked stops filing tickets.
export const ProjectMailCard = ({ projectId }: ProjectMailCardProps) => {
  const action = useActionState({ permission: "projects:write", projectId, verb: "file mail as tickets" });
  const { data } = useFetchProjectMailAddress(projectId, action.state === "live");
  const setAddress = useSetProjectMailAddress(projectId);
  if (action.state === "hidden") return null;

  return (
    <SettingsCard id="mail" title="Mail" description="Mail to this project's address lands in its backlog as a ticket labelled email.">
      <SettingsRows>
        <SettingsRow
          label="File mail as tickets"
          description={data && !data.inbound_on && "Nothing arrives until an admin turns on inbound mail under Connectors, Email."}
        >
          <Switch
            aria-label="File mail as tickets"
            checked={data?.enabled ?? false}
            disabled={action.state !== "live" || !data || setAddress.isPending}
            onCheckedChange={(on) => setAddress.mutate(on)}
          />
        </SettingsRow>
        {data?.address && (
          <SettingsRow label="Address" description="Anyone who has it can file a ticket. Turn it off and on for a new one." stacked>
            <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-2">
              <code className="min-w-0 truncate font-mono text-xs text-foreground">{data.address}</code>
              <CopyButton value={data.address} label="Copy address" iconOnly variant="ghost" />
              {data.dropped_last_hour > 0 && (
                <SettingsStatus tone="warning">{`${data.dropped_last_hour} ${data.dropped_last_hour === 1 ? "mail" : "mails"} dropped in the last hour`}</SettingsStatus>
              )}
            </div>
          </SettingsRow>
        )}
      </SettingsRows>
    </SettingsCard>
  );
};
