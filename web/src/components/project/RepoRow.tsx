import { useState } from "react";

import { RepoMark } from "@/components/ProviderMarks";
import { RepoFindingsChip } from "@/components/project/RepoFindingsChip";
import { RepoIssuesSwitch } from "@/components/project/RepoIssuesSwitch";
import { RepoSecretsSwitch } from "@/components/project/RepoSecretsSwitch";
import { SecretFindingsDialog } from "@/components/project/SecretFindingsDialog";
import { RowActionsMenu } from "@/components/settings/RowActionsMenu";
import { SettingsListRow } from "@/components/settings/SettingsListRow";
import { useRemoveProjectRepo } from "@/hooks/ProjectHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import { leavingRowClass } from "@/hooks/useRowGlide";
import { RepoRole } from "@/enums/Project";
import type { RepoRef } from "@/models/Project";
import { countLabel } from "@/utils/CountUtility";

interface RepoRowProps {
  projectId: string;
  // Called as the row starts to leave, so the list can glide the rows under it up once it is gone.
  onLeave?: () => void;
  repo: RepoRef;
  // How many of the project's services build from it; unknown until they load, or for a viewer without stacks.
  services: number | undefined;
}

export const RepoRow = ({ projectId, onLeave, repo, services }: RepoRowProps) => {
  const removeRepo = useRemoveProjectRepo();
  const [leaving, setLeaving] = useState(false);
  const [findingsOpen, setFindingsOpen] = useState(false);
  const { open: confirm } = useConfirmationDialog();

  const remove = async () => {
    const ok = await confirm({
      title: `Remove ${repo.full_name}?`,
      message: "Its pull requests stop linking to this project's tickets. The repository itself isn't touched, and you can add it again.",
      confirmLabel: "Remove repo",
    });
    if (!ok) return;
    setLeaving(true);
    onLeave?.();
    removeRepo.mutate({ owner: repo.owner, name: repo.name }, { onError: () => setLeaving(false) });
  };

  const tests = repo.role === RepoRole.Tests;
  const github = repo.connector_id === "github";
  return (
    <>
    <SettingsListRow
      data-leaving={leaving || undefined}
      className={leavingRowClass}
      lead={<RepoMark connector={repo.connector_id} className="size-3.5 text-muted-foreground" />}
      name={<span className="truncate font-mono text-row" title={repo.full_name}>{repo.full_name}</span>}
      meta={
        <span className="flex min-w-0 items-baseline gap-2">
          <span className="shrink-0 rounded-full border border-border bg-foreground/[0.04] px-2 py-0.5" title={tests ? "Tests, never deployed" : undefined}>{tests ? "Tests" : "App"}</span>
          {services !== undefined && <span className="min-w-0 truncate">{countLabel(services, "service")}</span>}
          {github && <RepoFindingsChip projectId={projectId} repo={repo} onOpen={() => setFindingsOpen(true)} />}
        </span>
      }
      control={
        github && (
          <span className="flex items-center gap-3">
            <RepoIssuesSwitch projectId={projectId} repo={repo} />
            <RepoSecretsSwitch projectId={projectId} repo={repo} />
          </span>
        )
      }
      actions={
        <RowActionsMenu
          subject={repo.full_name}
          projectId={projectId}
          actions={[
            ...(github ? [{ label: "Secret findings", permission: "repositories:findings" as const, verb: "see secret findings", onSelect: () => setFindingsOpen(true) }] : []),
            { label: "Remove", destructive: true, permission: "projects:write", verb: "remove repositories", onSelect: () => void remove() },
          ]}
        />
      }
    />
    {github && <SecretFindingsDialog projectId={projectId} repo={repo} open={findingsOpen} onOpenChange={setFindingsOpen} />}
    </>
  );
};
