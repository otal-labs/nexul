import { Download, ShieldCheck } from "lucide-react";

import { ActionButton } from "@/components/action/ActionButton";
import { CopyButton } from "@/components/settings/CopyButton";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsStatus } from "@/components/settings/SettingsStatus";
import { useCheckAuditChain, useExportAuditProof } from "@/hooks/AuditChainHooks";
import type { ChainReport } from "@/models/AuditChain";
import { formatRelativeTime } from "@/utils/TimeUtility";

const REASONS = {
  missing: "rows before it are missing",
  changed: "it, or the row before it, was changed",
  unknown_version: "it was hashed in a way this version does not know",
};

const rows = (n: number) => `${n.toLocaleString()} ${n === 1 ? "row" : "rows"}`;

const intactDetail = (r: ChainReport) =>
  [rows(r.checked), r.from && `from the checkpoint ${formatRelativeTime(r.from.created_at)}`, r.unchained ? `${rows(r.unchained)} from before the chain` : undefined]
    .filter(Boolean)
    .join(" · ");

// The head as seq:hash is what a person copies out of Nexul; verify.py --expect checks it is still on the chain later.
const Result = ({ report }: { report: ChainReport }) => (
  <span className="flex min-w-0 flex-col gap-1">
    {report.break && (
      <SettingsStatus tone="destructive" detail={`row ${report.break.id ?? report.break.seq}: ${REASONS[report.break.reason]}`}>
        {`Broken at #${report.break.seq}`}
      </SettingsStatus>
    )}
    {report.intact && (
      <SettingsStatus tone="success" detail={intactDetail(report)}>
        Intact
      </SettingsStatus>
    )}
    {report.intact && report.head && (
      <span className="flex min-w-0 items-center gap-1 rounded-md bg-surface-2 py-0.5 pr-0.5 pl-2.5 ring-1 ring-border">
        <code className="min-w-0 flex-1 truncate font-mono text-xs" data-testid="audit-chain-head">{`${report.head.seq}:${report.head.hash}`}</code>
        <CopyButton value={`${report.head.seq}:${report.head.hash}`} label="Copy head" iconOnly variant="ghost" />
      </span>
    )}
  </span>
);

// Its own card on Read audit log, apart from the audit settings, which need Read instance settings.
export const AuditChainSection = () => {
  const check = useCheckAuditChain();
  const proof = useExportAuditProof();
  return (
    <SettingsCard
      id="audit-chain"
      title="Audit hash chain"
      description="Each row's hash covers the row before it, so an edited or removed row shows. Copy the head somewhere you trust to check against later."
      icon={ShieldCheck}
    >
      <div className="flex flex-col gap-3">
        {check.data && <Result report={check.data} />}
        <div className="flex flex-wrap items-center gap-2">
          <ActionButton permission="audit:read" verb="check the audit chain" variant="outline" size="sm" icon={ShieldCheck} loading={check.isPending} onClick={() => check.mutate()}>
            Check chain
          </ActionButton>
          <ActionButton permission="audit:read" verb="export the audit proof" variant="outline" size="sm" icon={Download} loading={proof.isPending} onClick={() => proof.mutate()}>
            Export proof
          </ActionButton>
        </div>
      </div>
    </SettingsCard>
  );
};
