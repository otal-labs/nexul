import type { BackupProposal, BackupSettings } from "@nexul/client-core/backups";

import { ActionButton } from "@/components/action/ActionButton";
import { InlineNotice } from "@/components/InlineNotice";
import { microheaderClass } from "@/components/Microheader";
import { Button } from "@/components/ui/button";
import { useApproveBackupProposal, useDismissBackupProposal } from "@/hooks/BackupHooks";
import { usePersonNamer } from "@/hooks/usePersonNamer";
import { cn } from "@/lib/utils";
import { proposalShown } from "@/models/Backup";
import { formatRelativeTime } from "@/utils/TimeUtility";

interface Field {
  label: string;
  now: string;
  proposed: string | undefined;
}

const onOff = (on: boolean) => (on ? "On" : "Off");

const fieldsOf = (s: BackupSettings, p: BackupProposal): Field[] => [
  { label: "Endpoint", now: s.endpoint, proposed: p.endpoint },
  { label: "Bucket", now: s.bucket, proposed: p.bucket },
  { label: "Folder", now: s.prefix, proposed: p.prefix },
  { label: "Region", now: s.region, proposed: p.region },
  { label: "Access key ID", now: s.access_key_id, proposed: p.access_key_id },
  { label: "Secret access key", now: s.secret_access_key_set ? "Saved, never shown" : "", proposed: p.secret_reference },
  { label: "Keep", now: String(s.keep), proposed: p.keep?.toString() },
  { label: "Every night", now: onOff(s.enabled), proposed: p.enabled === undefined ? undefined : onOff(p.enabled) },
];

// A dash, which no proposed value may hold, so a folder named "None" can't read as an empty one.
const Value = ({ value }: { value: string }) =>
  value === "" ? (
    <>
      <span aria-hidden>—</span>
      <span className="sr-only">Empty</span>
    </>
  ) : (
    value
  );

const valueClass = "py-2 font-mono text-xs leading-5 break-all whitespace-pre-wrap";

const FieldRow = ({ field: { label, now, proposed = now } }: { field: Field }) => {
  const changes = proposed !== now;
  return (
    <tr className="align-top">
      <th scope="row" className="py-2 pr-4 text-left font-medium">
        {label}
      </th>
      <td className={cn(valueClass, "pr-4 text-muted-foreground")}>
        <Value value={now} />
      </td>
      <td className={cn(valueClass, changes ? "font-semibold" : "text-muted-foreground")}>
        <span className="sr-only">{changes ? "Changes to " : "Stays "}</span>
        {/* A space is marked, since one at the end of a wrapped line draws as nothing. */}
        <Value value={changes ? proposed.replaceAll(" ", "␣") : proposed} />
      </td>
    </tr>
  );
};

interface BackupProposalPanelProps {
  settings: BackupSettings;
  proposal: BackupProposal;
  // What the person has read; the card keeps it, since this panel unmounts when a proposal goes and the next one comes.
  read: string;
  onRead: (shown: string) => void;
}

// The change an agent proposed beside the settings as they are, every value in full: a changed endpoint sends the whole database elsewhere.
export const BackupProposalPanel = ({ settings, proposal, read, onRead }: BackupProposalPanelProps) => {
  const nameOf = usePersonNamer();
  const approve = useApproveBackupProposal();
  const dismiss = useDismissBackupProposal();
  const busy = approve.isPending || dismiss.isPending;
  const moved = read !== proposalShown(proposal);

  return (
    <section aria-labelledby="backup-proposal-title" className="mb-5 space-y-3 rounded-lg border border-warning/50 p-4">
      <header className="space-y-1">
        <h3 id="backup-proposal-title" className="text-sm font-semibold">
          A change waits for your approval
        </h3>
        <p className="text-xs break-words text-muted-foreground">
          Proposed for {nameOf(proposal.proposed_by)}
          {proposal.token_name && (
            <>
              {" with the token "}
              <bdi>“{proposal.token_name}”</bdi>
            </>
          )}
          , {formatRelativeTime(proposal.proposed_at)}
        </p>
      </header>
      <table className="w-full table-fixed text-row">
        <thead>
          <tr className="border-b border-border text-left">
            <th scope="col" className={cn(microheaderClass, "w-[26%] pb-2")}>
              Setting
            </th>
            <th scope="col" className={cn(microheaderClass, "w-[34%] pb-2")}>
              Now
            </th>
            <th scope="col" className={cn(microheaderClass, "pb-2")}>
              Proposed
            </th>
          </tr>
        </thead>
        <tbody className="divide-y divide-border">
          {fieldsOf(settings, proposal).map((field) => (
            <FieldRow key={field.label} field={field} />
          ))}
        </tbody>
      </table>
      {moved && (
        <InlineNotice title="This changed while you had it open" tone="warning">
          Read the values again before you decide.
        </InlineNotice>
      )}
      {proposal.blocked && (
        <InlineNotice title="This can't be approved" tone="warning">
          {`Because ${proposal.blocked}. Dismiss it, and have the change proposed again if you still want it.`}
        </InlineNotice>
      )}
      {/* The two states sit at opposite ends, so a second click never lands on Approve. */}
      <div className={cn("flex flex-wrap items-center gap-2", moved ? "justify-start" : "justify-end")}>
        {moved && (
          <Button type="button" size="sm" variant="outline" disabled={busy} onClick={() => onRead(proposalShown(proposal))}>
            I have read it
          </Button>
        )}
        {!moved && (
          <>
            <ActionButton
              permission="instance:write"
              verb="dismiss a proposed change"
              type="button"
              variant="ghost"
              size="sm"
              loading={dismiss.isPending}
              disabled={busy}
              onClick={() => dismiss.mutate(proposal)}
            >
              Dismiss
            </ActionButton>
            {!proposal.blocked && (
              <ActionButton
                permission="instance:write"
                verb="approve a proposed change"
                type="button"
                size="sm"
                loading={approve.isPending}
                disabled={busy}
                onClick={() => approve.mutate(proposal)}
              >
                Approve
              </ActionButton>
            )}
          </>
        )}
      </div>
    </section>
  );
};
