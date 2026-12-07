import { Trash2 } from "lucide-react";
import { Link } from "react-router";

import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Fact } from "@/components/Fact";
import { InlineNotice } from "@/components/InlineNotice";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ConfirmDestroyButton } from "@/components/settings/ConfirmDestroyButton";
import { Switch } from "@/components/ui/switch";
import { SettingsRow, SettingsRows } from "@/components/settings/SettingsRow";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsStatus, type SettingsStatusTone } from "@/components/settings/SettingsStatus";
import { LicenseKeyDialog } from "@/ee/components/LicenseKeyDialog";
import { useLicense, useRemoveLicense, useSetLicenseAutoRefresh } from "@/ee/hooks/LicenseHooks";
import { featureDescription, featureLabel, featureLink, formatExpiry, LicenseState, type License } from "@/ee/models/License";
import { useHasInstancePermission } from "@/hooks/AccessHooks";
import { daysUntil } from "@/utils/TimeUtility";

const statusOf = (license: License): { headline: string; tone: SettingsStatusTone } => {
  if (license.state === LicenseState.Active) return { headline: "Active", tone: "success" };
  if (license.state === LicenseState.Expiring) {
    return { headline: `Expires in ${daysUntil(license.expires_at ?? "")} days`, tone: "warning" };
  }
  if (license.state === LicenseState.Expired) return { headline: "Expired", tone: "destructive" };
  if (license.state === LicenseState.Invalid) return { headline: "Not valid here", tone: "destructive" };
  return { headline: "No key", tone: "muted" };
};

const LicenseStatus = () => {
  const { data } = useLicense();
  if (!data) return null;
  const { headline, tone } = statusOf(data);
  return <SettingsStatus tone={tone}>{headline}</SettingsStatus>;
};

const LicenseFacts = ({ license }: { license: License }) => (
  <dl className="grid grid-cols-2 gap-x-6 gap-y-4">
    <Fact plain label="Licensee">{license.licensee}</Fact>
    <Fact plain label="Expires">{license.expires_at && formatExpiry(license.expires_at)}</Fact>
    <div className="col-span-2">
      <Fact plain label="Instance">
        <span className="font-mono break-all">{license.instance_url}</span>
      </Fact>
    </div>
  </dl>
);

// A feature's own card holds its status; a key that includes it points there, so the same word isn't shown twice.
const FeatureRow = ({ feature, on }: { feature: string; on: boolean }) => {
  const to = featureLink(feature);
  return (
    <SettingsRow label={featureLabel(feature)} description={featureDescription(feature)}>
      {on && to && (
        <Link to={to} aria-label={`Open ${featureLabel(feature)}`} className="hit-area text-sm text-brand underline-offset-4 hover:underline">
          Open
        </Link>
      )}
      {on && !to && <SettingsStatus tone="success">Unlocked</SettingsStatus>}
      {!on && <SettingsStatus tone="muted">Off</SettingsStatus>}
    </SettingsRow>
  );
};

// What this key unlocks, one row per feature, so a feature's own card says the same thing as its row here.
const LicenseFeatures = ({ license }: { license: License }) => (
  <SettingsRows>
    {license.features.map((feature) => (
      <FeatureRow key={feature} feature={feature} on={license.state === LicenseState.Active || license.state === LicenseState.Expiring} />
    ))}
  </SettingsRows>
);

// Off until an owner turns it on, since it is the one request this instance makes to anyone; the text says what it sends.
const AutoRefreshRow = ({ on }: { on: boolean }) => {
  const set = useSetLicenseAutoRefresh();
  return (
    <SettingsRow
      label="Fetch the next key automatically"
      htmlFor="license-auto-refresh"
      description="Fetch the next key from cloud.nexul.io about 7 days before this one expires. The request sends this key and nothing else. Keys bought at cloud.nexul.io can refresh; keys sent by email can't."
    >
      <Switch id="license-auto-refresh" checked={on} disabled={set.isPending} onCheckedChange={(next) => set.mutate(next)} />
    </SettingsRow>
  );
};

const LicenseBody = ({ license }: { license: License }) => {
  const canChange = useHasInstancePermission("instance:write");
  return (
    <div className="space-y-4">
      {license.state === LicenseState.None && <EmptyRow flush>This instance runs without enterprise features.</EmptyRow>}
      {license.licensee !== "" && <LicenseFacts license={license} />}
      {license.licensee !== "" && license.features.length > 0 && <LicenseFeatures license={license} />}
      {license.state === LicenseState.Expired && (
        <InlineNotice title="The enterprise features are off" tone="warning">
          Everything they made is kept. Paste a renewed key to turn them back on.
        </InlineNotice>
      )}
      {license.problem && <InlineNotice title="This key unlocks nothing here">{license.problem}</InlineNotice>}
      {canChange && license.state !== LicenseState.None && (
        <SettingsRows>
          <AutoRefreshRow on={license.auto_refresh} />
        </SettingsRows>
      )}
    </div>
  );
};

const RemoveLicenseButton = () => {
  const remove = useRemoveLicense();
  return (
    <ConfirmDestroyButton
      icon={Trash2}
      idleLabel="Remove key"
      confirmLabel="Remove"
      labelled
      loading={remove.isPending}
      onConfirm={() => remove.mutate()}
      gate={{ permission: "instance:write", verb: "remove the license key" }}
    />
  );
};

// The card's state and its actions share the header, as the Version card's do.
const LicenseActions = ({ license }: { license: License }) => {
  const held = license.state !== LicenseState.None;
  return (
    <>
      <LicenseStatus />
      {held && <RemoveLicenseButton />}
      <LicenseKeyDialog replacing={held} />
    </>
  );
};

export const LicenseSection = () => {
  const { data, isPending, error } = useLicense();

  return (
    <SettingsCard
      id="license"
      title="License"
      description="A license key unlocks the enterprise features on this instance. It's checked here, without contacting anyone."
      aside={data && <LicenseActions license={data} />}
    >
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {data && <LicenseBody license={data} />}
    </SettingsCard>
  );
};
