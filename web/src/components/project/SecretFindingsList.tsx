import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { SecretFindingRow } from "@/components/project/SecretFindingRow";
import { settingsListClass } from "@/components/settings/SettingsRow";
import { useFetchSecretFindings } from "@/hooks/SecretScanHooks";
import type { RepoRef } from "@/models/Project";

interface SecretFindingsListProps {
  projectId: string;
  repo: RepoRef;
  dismissed: boolean;
}

export const SecretFindingsList = ({ projectId, repo, dismissed }: SecretFindingsListProps) => {
  const { data, error, isPending } = useFetchSecretFindings(projectId, repo.owner, repo.name, dismissed, true);
  return (
    <div>
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {data && data.items.length === 0 && <EmptyRow flush>No secrets found.</EmptyRow>}
      {data && data.items.length > 0 && (
        <ul className={settingsListClass}>
          {data.items.map((finding) => <SecretFindingRow key={finding.id} finding={finding} />)}
        </ul>
      )}
      {data && data.total > data.items.length && (
        <p className="pt-2 text-xs text-muted-foreground">Showing the newest {data.items.length} of {data.total}.</p>
      )}
    </div>
  );
};
