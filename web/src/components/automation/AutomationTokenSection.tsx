import { KeyRound } from "lucide-react";
import { useState } from "react";

import { AutomationTokenReveal } from "@/components/automation/AutomationTokenReveal";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsStatus } from "@/components/settings/SettingsStatus";
import { ActionButton } from "@/components/action/ActionButton";
import { useMintAutomationToken, useRevokeAutomationToken } from "@/hooks/AutomationHooks";
import { useFetchPermissionCatalog } from "@/hooks/PermissionHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import type { Automation } from "@/models/Automation";
import { SCOPES_AS_BEFORE } from "@/models/Permission";
import { formatShortDate } from "@/utils/TimeUtility";

interface AutomationTokenSectionProps {
  automation: Automation;
}

// Rotating mints a fresh token (shown once, via the shared reveal) and retires the old one; revoking cuts access at once.
export const AutomationTokenSection = ({ automation }: AutomationTokenSectionProps) => {
  const mint = useMintAutomationToken(automation.id);
  const revoke = useRevokeAutomationToken(automation.id);
  const { data: catalog } = useFetchPermissionCatalog();
  const { open: confirm } = useConfirmationDialog();
  const [rotated, setRotated] = useState<string | null>(null);
  const revoked = !!automation.token_revoked_at;
  const labelOf = (scope: string) => catalog?.find((entry) => entry.value === scope)?.label;
  // The catalog lists each domain read first, as the scope grid does.
  const catalogIndex = (scope: string) => {
    const at = catalog?.findIndex((entry) => entry.value === scope) ?? -1;
    return at === -1 ? Number.MAX_SAFE_INTEGER : at;
  };

  const onRotate = async () => {
    const ok = await confirm({
      title: "Rotate this token?",
      message: "The current token stops working now. The new one shows once.",
      confirmLabel: "Rotate token",
      destructive: false,
    });
    if (ok) mint.mutate(undefined, { onSuccess: (result) => setRotated(result.token) });
  };

  const onRevoke = async () => {
    const ok = await confirm({
      title: "Revoke this token?",
      message: "The automation loses its access at once. Rotate later to give it a new token.",
      confirmLabel: "Revoke token",
    });
    if (ok) revoke.mutate();
  };

  return (
    <SettingsCard
      id="token"
      title="Token"
      description="What its code may do."
      aside={
        automation.token_prefix && (
          <SettingsStatus tone={revoked ? "destructive" : "success"}>
            {revoked && automation.token_revoked_at ? `Revoked ${formatShortDate(automation.token_revoked_at)}` : "Active"}
          </SettingsStatus>
        )
      }
      footer={
        <>
          <div className="ml-auto flex items-center gap-1">
            {!revoked && (
              <ActionButton permission="automations:write" verb="revoke automation tokens" type="button" variant="ghost" size="sm" liveClassName="hover:text-destructive" onClick={() => void onRevoke()} loading={revoke.isPending}>
                Revoke
              </ActionButton>
            )}
            <ActionButton permission="automations:write" verb="rotate automation tokens" type="button" variant="outline" size="sm" onClick={() => void onRotate()} loading={mint.isPending}>
              Rotate
            </ActionButton>
          </div>
        </>
      }
    >
      <div className="space-y-5">
        {automation.token_prefix && (
          <div className="flex items-center gap-3">
            <span className="flex size-9 shrink-0 items-center justify-center rounded-md bg-surface-2 text-muted-foreground">
              <KeyRound className="size-4" aria-hidden />
            </span>
            <div className="min-w-0">
              <p className="font-mono text-sm">dat_…{automation.token_prefix}</p>
            </div>
          </div>
        )}
        {rotated && <AutomationTokenReveal token={rotated} />}
        {automation.scopes.includes(SCOPES_AS_BEFORE) && (
          <p className="text-sm">Made before an update, so these still allow what they did then. A new automation is held to exactly what you pick.</p>
        )}
        <ul className="divide-y divide-border rounded-md border border-border">
          {automation.scopes.filter((scope) => scope !== SCOPES_AS_BEFORE).sort((a, b) => catalogIndex(a) - catalogIndex(b)).map((scope) => (
            <li key={scope} className="flex items-center justify-between gap-3 px-3 py-2 text-sm">
              {labelOf(scope) && <span className="min-w-0 truncate">{labelOf(scope)}</span>}
              <span className="shrink-0 font-mono text-xs text-muted-foreground">{scope}</span>
            </li>
          ))}
        </ul>
      </div>
    </SettingsCard>
  );
};
