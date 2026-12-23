import { ExternalLink } from "lucide-react";

import { AcceptFindingForm } from "@/components/stack/AcceptFindingForm";
import { RowActionsMenu } from "@/components/settings/RowActionsMenu";
import { ColorDot, SettingsListRow } from "@/components/settings/SettingsListRow";
import { statusDotFor, type SettingsStatusTone } from "@/components/settings/SettingsStatus";
import { useFormDialog } from "@/hooks/useFormDialog";
import { useReopenFinding } from "@/hooks/StackScanHooks";
import type { Stack } from "@/models/Stack";
import { AcceptFindingFormSchema, type AcceptFindingFormData, type Severity, type StackFinding } from "@/models/StackScan";
import { formatRelativeTime } from "@/utils/TimeUtility";

const tones: Record<Severity, SettingsStatusTone> = { critical: "destructive", high: "warning", medium: "info", low: "muted", negligible: "muted", unknown: "muted" };

interface StackFindingRowProps {
  stack: Stack;
  finding: StackFinding;
}

// One vulnerability: how bad, which package and image, and what to raise it to.
export const StackFindingRow = ({ stack, finding }: StackFindingRowProps) => {
  const { open } = useFormDialog();
  const reopen = useReopenFinding(stack.id);
  const accept = () =>
    void open<AcceptFindingFormData>({
      title: `Accept ${finding.id}?`,
      description: "It leaves the list and stays accepted through later scans and deploys. You can take it back.",
      schema: AcceptFindingFormSchema,
      okLabel: "Accept",
      form: <AcceptFindingForm stackId={stack.id} findingId={finding.finding_id} />,
      formOptions: { defaultValues: { reason: "" } },
    });
  const action = finding.accepted ? { label: "Take back", onSelect: () => reopen.mutate(finding.finding_id) } : { label: "Accept…", onSelect: accept };
  return (
    <SettingsListRow
      className="py-2"
      lead={<ColorDot className={statusDotFor(tones[finding.severity], finding.severity === "unknown")} />}
      name={
        <span className="flex min-w-0 flex-1 flex-col gap-0.5">
          <span className="flex min-w-0 flex-wrap items-baseline gap-x-2">
            <span className="min-w-0 truncate font-mono text-row" title={finding.package}>{finding.package}</span>
            <span className="text-xs text-muted-foreground capitalize">{finding.severity}</span>
            {finding.url && (
              <a href={finding.url} target="_blank" rel="noopener noreferrer" className="inline-flex items-center gap-1 font-mono text-xs text-muted-foreground underline-offset-2 hover:text-foreground hover:underline">
                {finding.id}
                <ExternalLink aria-hidden className="size-3" />
              </a>
            )}
            {!finding.url && <span className="font-mono text-xs text-muted-foreground">{finding.id}</span>}
          </span>
          <span className="truncate text-xs text-muted-foreground" title={finding.image}>
            <span className="font-mono">{finding.installed}</span>
            {finding.fixed && <span className="font-mono text-foreground"> → {finding.fixed}</span>}
            {!finding.fixed && ", no fix yet"}
            {" in "}
            <span className="font-mono">{finding.image}</span>
          </span>
          {finding.accepted && (
            <span className="text-xs break-words text-muted-foreground">
              {`Accepted by ${finding.accepted.login || "someone"} ${formatRelativeTime(finding.accepted.at)}: ${finding.accepted.reason}`}
            </span>
          )}
        </span>
      }
      actions={<RowActionsMenu subject={finding.id} projectId={stack.project_id || undefined} actions={[{ ...action, permission: "stacks:write", verb: "accept this stack's vulnerabilities" }]} />}
    />
  );
};
