import { useMemo } from "react";

import type { DocChangeRequest } from "@nexul/client-core/docChanges";
import { personLabel } from "@nexul/client-core/person";

import { formatUpdatedAgo } from "@/components/doc/docTime";
import { HistoryCodeDiff } from "@/components/history/HistoryCodeDiff";
import { InlineNotice } from "@/components/InlineNotice";
import { PersonAvatar } from "@/components/PersonAvatar";
import { Button } from "@/components/ui/button";
import { useDecideDocChange } from "@/hooks/DocHooks";
import { usePerson } from "@/hooks/PeopleHooks";
import { bodyToBlocks, diffBlocks, groupRuns } from "@/utils/HistoryBlocksUtility";

interface DocChangeCardProps {
  docId: string;
  change: DocChangeRequest;
  /** The doc's live markdown, which the change is shown against. */
  current: string;
}

// One change request as History's code diff: the proposed text is a stranger's or an agent's until accepted, so it is shown as plain lines, never rendered.
export const DocChangeCard = ({ docId, change, current }: DocChangeCardProps) => {
  const person = usePerson(change.proposed_by);
  const label = personLabel(person);
  const decide = useDecideDocChange(docId);
  const runs = useMemo(
    () => (change.after === undefined ? [] : groupRuns(diffBlocks(bodyToBlocks(current, "code"), bodyToBlocks(change.after, "code")), 1, true)),
    [current, change.after],
  );
  const changes = runs.filter((run) => run.mark !== "same").length;
  const deciding = decide.isPending ? decide.variables?.accept : undefined;

  return (
    <article aria-label={`Change from ${label}`} className="space-y-3 border-t border-border pt-4">
      <header className="flex flex-wrap items-center gap-x-2 gap-y-1 text-row">
        <PersonAvatar login={person.login} name={label} src={person.avatar_url} label={label} />
        <span className="font-medium">{label}</span>
        {change.proposed_via && <span className="font-mono text-xs text-muted-foreground">via {change.proposed_via}</span>}
        <span className="text-xs text-muted-foreground">{formatUpdatedAgo(change.proposed_at)}</span>
        <div className="ml-auto flex gap-2">
          <Button variant="outline" size="sm" loading={deciding === false} disabled={decide.isPending} onClick={() => decide.mutate({ id: change.id, accept: false })}>
            Decline
          </Button>
          <Button size="sm" loading={deciding === true} disabled={decide.isPending || !!change.stale} onClick={() => decide.mutate({ id: change.id, accept: true })}>
            Accept
          </Button>
        </div>
      </header>
      {change.stale && (
        <InlineNotice tone="warning" title="Stale: the doc changed under this request">
          {change.stale}. Decline it and ask for a new one.
        </InlineNotice>
      )}
      {!change.stale && <HistoryCodeDiff runs={runs} changes={changes} />}
    </article>
  );
};
