import { secretScanOf } from "@nexul/client-core/secretFindings";

import { ActionSwitch } from "@/components/action/ActionSwitch";
import { useFetchSecretScans, useSetSecretScan } from "@/hooks/SecretScanHooks";
import type { RepoRef } from "@/models/Project";

interface RepoSecretsSwitchProps {
  projectId: string;
  repo: RepoRef;
}

// On, each push to the default branch is read for secrets through GitHub; only an Owner turns it on.
export const RepoSecretsSwitch = ({ projectId, repo }: RepoSecretsSwitchProps) => {
  const { data: scans } = useFetchSecretScans(projectId);
  const setScan = useSetSecretScan(projectId);
  const on = secretScanOf(scans, repo.owner, repo.name)?.enabled ?? false;
  return (
    <label className="flex items-center gap-2 text-xs text-muted-foreground">
      Secrets
      <ActionSwitch
        permission="repositories:scan"
        projectId={projectId}
        verb="scan repositories for secrets"
        aria-label={`Scan ${repo.full_name}'s pushes for secrets`}
        checked={on}
        disabled={!scans}
        onCheckedChange={(enabled) => setScan.mutate({ owner: repo.owner, repo: repo.name, enabled })}
      />
    </label>
  );
};
