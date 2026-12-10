import { ActionSwitch } from "@/components/action/ActionSwitch";
import { CopyButton } from "@/components/settings/CopyButton";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsRow, SettingsRows } from "@/components/settings/SettingsRow";
import { useFetchProjectCIReports, useSetProjectCIReports } from "@/hooks/CIReportHooks";
import { useActionState } from "@/hooks/useActionState";
import { formatRelativeTime } from "@/utils/TimeUtility";

interface ProjectCIReportsCardProps {
  projectId: string;
}

// Turning it off revokes the token, so off and on again is how a leaked one stops working.
export const ProjectCIReportsCard = ({ projectId }: ProjectCIReportsCardProps) => {
  const action = useActionState({ permission: "projects:write", projectId, verb: "take test reports from CI" });
  const { data } = useFetchProjectCIReports(projectId, action.state !== "hidden");
  const setReports = useSetProjectCIReports(projectId);
  const token = data?.enabled && setReports.data?.token;
  if (action.state === "hidden") return null;

  return (
    <SettingsCard
      id="ci-reports"
      title="CI test reports"
      description="CI sends a CTRF report per suite and commit; a ticket shows the counts and failed tests for its pull request's head."
    >
      <SettingsRows>
        <SettingsRow
          label="Take test reports from CI"
          description={data?.enabled && data.created_at && !token && `Token made ${formatRelativeTime(data.created_at)}. Turn it off and on for a new one.`}
        >
          <ActionSwitch
            permission="projects:write"
            projectId={projectId}
            verb="take test reports from CI"
            aria-label="Take test reports from CI"
            checked={data?.enabled ?? false}
            disabled={!data || setReports.isPending}
            onCheckedChange={(on) => setReports.mutate(on)}
          />
        </SettingsRow>
        {token && (
          <SettingsRow label="Token" description="Shown once. Store it as a CI secret and send it as a bearer token." stacked>
            <div className="flex min-w-0 items-center gap-3">
              <code className="min-w-0 truncate font-mono text-xs text-foreground" data-testid="ci-report-token">
                {token}
              </code>
              <CopyButton value={token} label="Copy token" iconOnly variant="ghost" />
            </div>
          </SettingsRow>
        )}
      </SettingsRows>
    </SettingsCard>
  );
};
