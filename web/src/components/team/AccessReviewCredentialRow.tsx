import { Link } from "react-router";

import { Button } from "@/components/ui/button";
import { SettingsStatus } from "@/components/settings/SettingsStatus";
import { credentialKindLabel, credentialRemoval, type AccessReviewCredential } from "@/models/AccessReview";
import { workspacePath } from "@/models/Workspace";
import { formatRelativeTime } from "@/utils/TimeUtility";

const usedText = (c: AccessReviewCredential) => (c.last_used_at ? `Used ${formatRelativeTime(c.last_used_at)}` : "Never used");

// One credential: what it is, where it lives and who made it, its last use where recorded, and where it is removed.
export const AccessReviewCredentialRow = ({ credential: c }: { credential: AccessReviewCredential }) => {
  const maker = c.made_by && (c.made_by.name || c.made_by.login);
  const name = c.name || (c.kind === "calendar_feed" && maker ? `${maker}'s calendar` : credentialKindLabel[c.kind]);
  const meta = [credentialKindLabel[c.kind], c.place, maker && `by ${maker}`].filter(Boolean).join(" · ");
  const removal = credentialRemoval(c);
  return (
    <li className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-2 py-3" data-stale={c.stale || undefined}>
      <span className="min-w-0 flex-1 space-y-0.5">
        <span className="flex min-w-0 items-center gap-2">
          <span dir="auto" className="truncate text-sm font-medium" title={name}>
            {name}
          </span>
          {c.stale && <SettingsStatus tone="warning">Stale</SettingsStatus>}
        </span>
        <span dir="auto" className="block truncate text-xs text-muted-foreground" title={meta}>
          {meta}
        </span>
      </span>
      <span className="w-28 shrink-0 text-right text-xs text-muted-foreground tabular-nums">
        {!c.tracks_use && "Use not recorded"}
        {c.tracks_use && usedText(c)}
      </span>
      <span className="flex w-36 shrink-0 justify-end">
        {"path" in removal && (
          <Button asChild variant="outline" size="sm">
            <Link to={c.workspace_slug ? workspacePath(c.workspace_slug, removal.path) : removal.path} aria-label={`${removal.label}: ${name}`}>
              {removal.label}
            </Link>
          </Button>
        )}
        {"note" in removal && <span className="text-right text-xs text-muted-foreground">{removal.note}</span>}
      </span>
    </li>
  );
};
