import { useState } from "react";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { PRDiffView } from "@/components/diff/PRDiffView";
import { PRChip } from "@/components/ticket/PRChip";
import { Button } from "@/components/ui/button";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useFetchPRDiff } from "@/hooks/DiffHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import { useLatestCallback } from "@/hooks/useLatestCallback";
import type { PRDiff } from "@/models/Diff";
import type { PRLink, Ticket } from "@/models/Ticket";

interface TicketChangesTabProps {
  ticket: Ticket;
  workspaceId: string;
  /** The ticket's linked pull requests, at least one. */
  prs: PRLink[];
}

const prKey = (pr: PRLink) => `${pr.owner}/${pr.repo}#${pr.number}`;

// Opens on the newest open pull request, the one under review.
const firstShown = (prs: PRLink[]) => prs.filter((pr) => pr.state === "open").at(-1) ?? prs.at(-1);

export const TicketChangesTab = ({ ticket, workspaceId, prs }: TicketChangesTabProps) => {
  const [picked, setPicked] = useState<string>();
  const pr = prs.find((p) => prKey(p) === picked) ?? firstShown(prs);
  if (!pr) return null;

  return (
    <div className="space-y-4 pt-4">
      <div className="flex flex-wrap items-center gap-2 text-sm">
        {prs.length > 1 && (
          <Select value={prKey(pr)} onValueChange={setPicked}>
            <SelectTrigger aria-label="Pull request" className="w-auto max-w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {prs.map((p) => (
                <SelectItem key={prKey(p)} value={prKey(p)}>
                  {prKey(p)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        )}
        <PRChip pr={pr} />
        <span dir="auto" className="min-w-0 truncate" title={pr.title}>
          {pr.title}
        </span>
      </div>
      <PRChanges key={prKey(pr)} ticket={ticket} workspaceId={workspaceId} pr={pr} />
    </div>
  );
};

const NO_DRAFTS: ReadonlySet<string> = new Set();

// Follows the pull request's newest commit until someone writes a comment: from then on the diff they are reading stays,
// and a push is offered instead of drawn over their text.
const PRChanges = ({ ticket, workspaceId, pr }: Omit<TicketChangesTabProps, "prs"> & { pr: PRLink }) => {
  const { data, isPending, error } = useFetchPRDiff(ticket.id, pr);
  const { open: confirm } = useConfirmationDialog();
  const [held, setHeld] = useState<PRDiff>();
  const [drafts, setDrafts] = useState(NO_DRAFTS);
  const diff = held ?? data;
  const behind = !!held && !!data && held.head_sha !== data.head_sha;

  const onDirty = useLatestCallback((composer: string, dirty: boolean) => {
    const next = new Set(drafts);
    if (dirty) next.add(composer);
    if (!dirty) next.delete(composer);
    setDrafts(next);
    if (dirty) setHeld(diff);
    if (next.size === 0 && !behind) setHeld(undefined);
  });

  const reload = async () => {
    const drop = drafts.size === 0 || (await confirm({ message: "The comment you haven't posted is dropped.", confirmLabel: "Drop and reload" }));
    if (!drop) return;
    setDrafts(NO_DRAFTS);
    setHeld(undefined);
  };

  return (
    <>
      {isPending && <LoadingDisplay />}
      {error && !diff && <ErrorDisplay error={error} title="Couldn't load the changes." />}
      {behind && (
        <div className="sticky top-0 z-10 flex items-center justify-between gap-2 rounded-lg border bg-(--panel-opaque) px-3 py-2 text-sm" role="status">
          <span>New commit</span>
          <Button size="sm" variant="outline" onClick={() => void reload()}>
            Reload
          </Button>
        </div>
      )}
      {diff && <PRDiffView ticket={ticket} workspaceId={workspaceId} pr={pr} diff={diff} onDirty={onDirty} />}
    </>
  );
};
