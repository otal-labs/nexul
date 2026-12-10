import { LogIn, Monitor, Trash2 } from "lucide-react";

import { ConfirmDestroyButton } from "@/components/settings/ConfirmDestroyButton";
import { PATAskToolsMenu } from "@/components/settings/PATAskToolsMenu";
import { PATProjectsMenu } from "@/components/settings/PATProjectsMenu";
import { SettingsStatus } from "@/components/settings/SettingsStatus";
import { useRevokePAT, useSetPATProjects } from "@/hooks/AuthHooks";
import type { PersonalAccessToken } from "@/models/User";
import { formatRelativeTime, formatShortDate } from "@/utils/TimeUtility";
import { projectsLabel } from "@/utils/TokenUtility";

interface PATRowProps {
  token: PersonalAccessToken;
}

// Revoking is irreversible, so it's gated behind ConfirmDestroyButton; a revoked token stays listed, greyed by its status.
export const PATRow = ({ token }: PATRowProps) => {
  const revoke = useRevokePAT();
  const setProjects = useSetPATProjects(token.id);
  const projectIds = token.project_ids ?? [];
  const lastUsed = token.last_used_at ? `last used ${formatRelativeTime(token.last_used_at)}` : "never used";

  return (
    <li className="flex min-h-14 items-center justify-between gap-3 py-2.5">
      <div className="min-w-0 space-y-1">
        <p className="flex min-w-0 items-center gap-2 text-sm font-medium">
          <span className="truncate" title={token.name}>
            {token.name}
          </span>
          {token.computer_id && (
            <span className="inline-flex shrink-0 items-center gap-1 text-xs font-normal text-muted-foreground">
              <Monitor className="size-3" aria-hidden />
              paired computer
            </span>
          )}
          {token.oauth_client_id && (
            <span className="inline-flex shrink-0 items-center gap-1 text-xs font-normal text-muted-foreground">
              <LogIn className="size-3" aria-hidden />
              signed-in app
            </span>
          )}
        </p>
        <p className="flex min-w-0">
          {token.revoked_at && <SettingsStatus tone="muted">Revoked {formatShortDate(token.revoked_at)}</SettingsStatus>}
          {!token.revoked_at && <SettingsStatus tone="success" detail={lastUsed}>Active</SettingsStatus>}
        </p>
        <p className="truncate text-xs text-muted-foreground tabular-nums">
          <span className="font-mono">dep_…{token.prefix}</span> · created {formatShortDate(token.created_at)} · {projectsLabel(projectIds.length).toLowerCase()}
        </p>
      </div>
      {!token.revoked_at && (
        <div className="flex shrink-0 items-center gap-1">
          <PATProjectsMenu name={token.name} selected={projectIds} onChange={(ids) => setProjects.mutate(ids)} disabled={setProjects.isPending} />
          <PATAskToolsMenu token={token} />
          <ConfirmDestroyButton
          icon={Trash2}
          idleLabel="Revoke"
          label={`Revoke ${token.name}`}
          confirmLabel="Revoke"
          labelled
          loading={revoke.isPending}
          onConfirm={() => revoke.mutate(token.id)}
          />
        </div>
      )}
    </li>
  );
};
