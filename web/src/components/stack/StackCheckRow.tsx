import { ActionSwitch } from "@/components/action/ActionSwitch";
import { RowActionsMenu } from "@/components/settings/RowActionsMenu";
import { ColorDot, SettingsListRow } from "@/components/settings/SettingsListRow";
import { statusDotFor } from "@/components/settings/SettingsStatus";
import { CheckHistory } from "@/components/stack/CheckHistory";
import { useUpdateStackCheck } from "@/hooks/StackCheckHooks";
import { useStackCheckActions } from "@/hooks/useStackCheckActions";
import { useStackActions } from "@/hooks/useStackActions";
import { checkOutcome, checkTone, type StackCheck } from "@/models/StackCheck";
import type { Stack } from "@/models/Stack";
import { formatShortDate } from "@/utils/TimeUtility";

const every = (seconds: number) => (seconds % 3600 === 0 ? `${seconds / 3600} h` : `${Math.round(seconds / 60)} min`);

// What it watches, unless its name already says so, how often, and the certificate's end once a probe has read it.
const metaOf = (c: StackCheck) => {
  const target = `${c.hostname ?? ""}${c.path === "/" ? "" : (c.path ?? "")}`;
  const parts =
    c.kind === "http"
      ? [target !== c.name && target, `every ${every(c.interval_seconds)}`]
      : [`heartbeat every ${every(c.interval_seconds)}`, `${every(c.grace_seconds)} grace`];
  return [...parts, c.cert_expires_at && `certificate to ${formatShortDate(c.cert_expires_at)}`].filter(Boolean).join(" · ");
};

interface StackCheckRowProps {
  stack: Stack;
  check: StackCheck;
  hostnames: string[];
  onPingURL: (url: string) => void;
}

export const StackCheckRow = ({ stack, check, hostnames, onPingURL }: StackCheckRowProps) => {
  const answer = useStackActions(stack);
  const update = useUpdateStackCheck(stack.id);
  const actions = useStackCheckActions(stack, check, hostnames, onPingURL);
  const tone = checkTone(check);

  return (
    <SettingsListRow
      lead={<ColorDot className={statusDotFor(tone, !check.enabled)} />}
      name={
        <span className="truncate" title={check.name}>
          {check.name}
        </span>
      }
      meta={<span className="truncate font-mono text-xs">{metaOf(check)}</span>}
      count={
        <span className="flex items-center gap-2">
          {check.history.length > 0 && <CheckHistory history={check.history} />}
          <span className={tone === "destructive" ? "text-destructive" : undefined}>{check.enabled ? checkOutcome(check.kind, check.status, check.status_code) : "Off"}</span>
        </span>
      }
      actions={<RowActionsMenu subject={check.name} actions={actions} projectId={stack.project_id || undefined} />}
      control={
        <ActionSwitch
          permission="stacks:write"
          projectId={stack.project_id || undefined}
          answer={answer("stacks:write")}
          verb="change this stack's checks"
          size="sm"
          aria-label={`Run ${check.name}`}
          checked={check.enabled}
          disabled={update.isPending}
          onCheckedChange={(enabled) => update.mutate({ id: check.id, patch: { enabled } })}
        />
      }
    />
  );
};
