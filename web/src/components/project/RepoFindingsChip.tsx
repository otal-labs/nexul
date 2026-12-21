import { secretScanOf } from "@nexul/client-core/secretFindings";

import { useFetchSecretScans } from "@/hooks/SecretScanHooks";
import type { RepoRef } from "@/models/Project";
import { countLabel } from "@/utils/CountUtility";

interface RepoFindingsChipProps {
  projectId: string;
  repo: RepoRef;
  onOpen: () => void;
}

// How many findings wait, shown only to who may see them and only while any do.
export const RepoFindingsChip = ({ projectId, repo, onOpen }: RepoFindingsChipProps) => {
  const { data: scans } = useFetchSecretScans(projectId);
  const open = secretScanOf(scans, repo.owner, repo.name)?.open ?? 0;
  return (
    open > 0 && (
      <button
        type="button"
        onClick={onOpen}
        className="shrink-0 rounded-full border border-destructive/30 bg-destructive/10 px-2 py-0.5 text-destructive transition-colors duration-150 ease-standard hover:bg-destructive/15"
      >
        {countLabel(open, "secret finding")}
      </button>
    )
  );
};
