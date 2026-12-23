import { useState } from "react";

import { IntegrationEventsDialog } from "@/components/integration/IntegrationEventsDialog";
import { IntegrationPermissionsDialog } from "@/components/integration/IntegrationPermissionsDialog";
import { RowActionsMenu } from "@/components/settings/RowActionsMenu";
import { ColorDot, SettingsListRow } from "@/components/settings/SettingsListRow";
import { statusDotFor, type SettingsStatusTone } from "@/components/settings/SettingsStatus";
import { useRemoveIntegration, useRetryIntegrationDeliveries } from "@/hooks/IntegrationHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import type { Integration, IntegrationDeliveryStatus } from "@/models/Integration";
import { formatRelativeTime } from "@/utils/TimeUtility";

const DELIVERY: Record<IntegrationDeliveryStatus, { word: string; tone: SettingsStatusTone }> = {
  pending: { word: "sending since", tone: "info" },
  delivered: { word: "delivered", tone: "success" },
  failed: { word: "retrying since", tone: "warning" },
  dead: { word: "failed", tone: "destructive" },
};

const lastDelivery = ({ last_delivery: last }: Integration) => (last ? `${DELIVERY[last.status].word} ${formatRelativeTime(last.created_at)}` : "nothing sent yet");

const dot = ({ installer_inactive: stopped, last_delivery: last, unheard }: Integration) => {
  if (stopped) return statusDotFor("muted", true);
  if (unheard?.length) return statusDotFor("warning");
  return statusDotFor(last ? DELIVERY[last.status].tone : "muted");
};

const meta = ({ webhook_url: url, topics = [], unheard = [], installer_inactive: stopped, failed_deliveries: failed = 0 }: Integration) => {
  if (stopped) return "Stopped: the account that added it isn't active";
  if (!url) return "no webhook, token only";
  const lost = unheard.length > 0 ? ` · ${unheard.length} not sent` : "";
  const undelivered = failed > 0 ? ` · ${failed} failed` : "";
  return `${new URL(url).host} · ${topics.length} ${topics.length === 1 ? "event" : "events"}${lost}${undelivered}`;
};

export const IntegrationRow = ({ integration }: { integration: Integration }) => {
  const [eventsOpen, setEventsOpen] = useState(false);
  const [permissionsOpen, setPermissionsOpen] = useState(false);
  const { open: confirm } = useConfirmationDialog();
  const remove = useRemoveIntegration();
  const retry = useRetryIntegrationDeliveries(integration.id);
  const failed = integration.installer_inactive ? 0 : (integration.failed_deliveries ?? 0);

  const onRemove = async () => {
    const ok = await confirm({
      title: `Remove ${integration.name}?`,
      message: "Its token stops working and it hears nothing more, at once. This can't be undone: adding it again makes a new token and secret.",
      confirmLabel: "Remove",
      destructive: true,
    });
    if (ok) remove.mutate(integration.id);
  };

  return (
    <SettingsListRow
      lead={<ColorDot className={dot(integration)} />}
      name={
        <span className="truncate" title={integration.name}>
          {integration.name}
        </span>
      }
      meta={meta(integration)}
      count={lastDelivery(integration)}
      actions={
        <>
          <RowActionsMenu
            subject={integration.name}
            actions={[
              { label: "Events", permission: "integrations:write", verb: "change an integration's events", disabled: !integration.webhook_url, hint: integration.webhook_url ? undefined : "It has no webhook URL", onSelect: () => setEventsOpen(true) },
              { label: "Permissions", permission: "integrations:write", verb: "change what an integration may do", onSelect: () => setPermissionsOpen(true) },
              ...(failed > 0
                ? [{ label: "Retry failed", permission: "integrations:write" as const, verb: "retry failed deliveries", disabled: retry.isPending, hint: `Sends ${failed} ${failed === 1 ? "delivery" : "deliveries"} again`, onSelect: () => retry.mutate() }]
                : []),
              { label: "Remove", destructive: true, permission: "integrations:delete", verb: "remove integrations", onSelect: () => void onRemove() },
            ]}
          />
          <IntegrationEventsDialog integration={integration} open={eventsOpen} onOpenChange={setEventsOpen} />
          <IntegrationPermissionsDialog integration={integration} open={permissionsOpen} onOpenChange={setPermissionsOpen} />
        </>
      }
    />
  );
};
