import { onCallText } from "@nexul/client-core/onCall";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { OnCallWeeks } from "@/components/settings/OnCallWeeks";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsRow, SettingsRows } from "@/components/settings/SettingsRow";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useFetchOnCall, useSetOnCall } from "@/hooks/OnCallHooks";
import { useFetchWorkspaceRoles } from "@/hooks/RoleHooks";
import { useActionState } from "@/hooks/useActionState";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { formatColumnTime } from "@/utils/TimeUtility";

const NOBODY = "none";

interface ProjectOnCallCardProps {
  projectId: string;
}

// Who reads the project's stacks sees who is on call; picking the role takes stacks:write.
export const ProjectOnCallCard = ({ projectId }: ProjectOnCallCardProps) => {
  const read = useActionState({ permission: "stacks:read", projectId });
  const write = useActionState({ permission: "stacks:write", projectId, verb: "set who is on call" });
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const { data: onCall, error } = useFetchOnCall(projectId, read.state === "live");
  const { data: roles = [] } = useFetchWorkspaceRoles(workspaceId);
  const set = useSetOnCall(projectId);
  if (read.state !== "live") return null;
  const roleId = onCall?.role_id ?? "";
  const unlisted = roleId !== "" && !roles.some((r) => r.id === roleId);

  return (
    <SettingsCard
      id="on-call"
      title="On call"
      description="A service that crashes pages one person until they acknowledge it: every 5 minutes for up to an hour, in their inbox and on their phones. The people who hold the role take a week each, from Monday 00:00 UTC. Branch deployments page nobody."
    >
      {error && <ErrorDisplay error={error} title="Couldn't load who is on call." />}
      {!error && (
        <SettingsRows>
          <SettingsRow label="Role on call" description={onCall && onCallText(onCall, formatColumnTime)} htmlFor="on-call-role">
            <Select value={roleId || NOBODY} onValueChange={(v) => set.mutate(v === NOBODY ? "" : v)} disabled={!onCall || set.isPending || write.state !== "live"}>
              <SelectTrigger id="on-call-role" className="w-48">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={NOBODY}>Nobody</SelectItem>
                {unlisted && <SelectItem value={roleId}>{onCall?.role || "Deleted role"}</SelectItem>}
                {roles.map((r) => (
                  <SelectItem key={r.id} value={r.id}>
                    {r.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </SettingsRow>
          {!!onCall?.weeks?.length && (
            <SettingsRow
              stacked
              label="Weeks"
              description="If a week of yours doesn't suit you, ask someone else in the role to take it. It stays yours until they accept."
            >
              <OnCallWeeks projectId={projectId} weeks={onCall.weeks} people={onCall.people ?? []} />
            </SettingsRow>
          )}
        </SettingsRows>
      )}
    </SettingsCard>
  );
};
