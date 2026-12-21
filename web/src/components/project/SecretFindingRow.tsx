import { secretKindLabel, type SecretFinding } from "@nexul/client-core/secretFindings";
import { shortSha } from "@nexul/client-core/ticketEvidence";

import { DismissFindingForm } from "@/components/project/DismissFindingForm";
import { RowActionsMenu } from "@/components/settings/RowActionsMenu";
import { SettingsListRow } from "@/components/settings/SettingsListRow";
import { useRestoreSecretFinding } from "@/hooks/SecretScanHooks";
import { useFormDialog } from "@/hooks/useFormDialog";
import { cn } from "@/lib/utils";
import { DismissFindingFormSchema, type DismissFindingFormData } from "@/models/SecretScan";
import { formatRelativeTime } from "@/utils/TimeUtility";

interface SecretFindingRowProps {
  finding: SecretFinding;
}

// One finding: where, what kind, whether it is certain, and the masked line; never the value.
export const SecretFindingRow = ({ finding }: SecretFindingRowProps) => {
  const { open } = useFormDialog();
  const restore = useRestoreSecretFinding(finding.project_id);
  const where = `${finding.path}:${finding.line}`;
  const dismiss = () =>
    void open<DismissFindingFormData>({
      title: `Dismiss ${where}?`,
      description: "It stays dismissed for this commit and line, and you can restore it.",
      schema: DismissFindingFormSchema,
      okLabel: "Dismiss",
      form: <DismissFindingForm projectId={finding.project_id} findingId={finding.id} />,
      formOptions: { defaultValues: { reason: "" } },
    });
  const action = finding.dismissed
    ? { label: "Restore", onSelect: () => restore.mutate({ id: finding.id }) }
    : { label: "Dismiss", onSelect: dismiss };
  return (
    <SettingsListRow
      className={cn("py-2", finding.dismissed && "opacity-60")}
      name={
        <span className="flex min-w-0 flex-1 flex-col gap-1">
          <span className="flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-1">
            <span className="min-w-0 truncate font-mono text-row" title={where}>{where}</span>
            <span
              className={cn(
                "shrink-0 rounded-full border px-2 py-0.5 text-xs",
                finding.held ? "border-destructive/30 bg-destructive/10 text-destructive" : "border-border bg-foreground/[0.04] text-muted-foreground",
              )}
              title={finding.held ? "A value this instance holds, matched by value" : "Matched by its shape; it may be an example"}
            >
              {finding.held ? "Certain" : "Possible"}
            </span>
            <span className="shrink-0 text-xs text-muted-foreground">
              {secretKindLabel(finding.kind)} · <span className="font-mono">{shortSha(finding.commit)}</span> · {formatRelativeTime(finding.found_at)}
            </span>
          </span>
          <code className="block truncate rounded-sm bg-foreground/[0.04] px-1.5 py-0.5 font-mono text-xs text-muted-foreground" title={finding.excerpt}>
            {finding.excerpt}
          </code>
          <span className="text-xs text-muted-foreground">
            {finding.dismissed && `Dismissed by ${finding.dismissed.by_login || "someone"}: ${finding.dismissed.reason}`}
            {!finding.dismissed && finding.advice}
          </span>
        </span>
      }
      actions={
        <RowActionsMenu
          subject={where}
          projectId={finding.project_id}
          actions={[{ ...action, permission: "repositories:findings", verb: "dismiss secret findings" }]}
        />
      }
    />
  );
};
