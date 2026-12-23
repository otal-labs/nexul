import { GatewaysSection } from "@/components/dns/GatewaysSection";
import { TrialSettingsSection } from "@/components/dns/TrialSettingsSection";
import { TunnelsSection } from "@/components/dns/TunnelsSection";
import { BackupsSection } from "@/components/backups/BackupsSection";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ImageScansSection } from "@/components/settings/ImageScansSection";
import { PlayTracesSection } from "@/components/settings/PlayTracesSection";
import { PrivateNetworkTargetsSection } from "@/components/settings/PrivateNetworkTargetsSection";
import { SpeechServiceSection } from "@/components/settings/SpeechServiceSection";
import { AuditChainSection } from "@/components/settings/AuditChainSection";
import { ArchivedWorkspacesSection } from "@/components/settings/ArchivedWorkspacesSection";
import { ConnectorsSettingsPanel } from "@/components/settings/ConnectorsSettingsPanel";
import { FailedEventsSection } from "@/components/settings/FailedEventsSection";
import { InstanceAccessSection } from "@/components/settings/InstanceAccessSection";
import { InstanceUrlSection } from "@/components/settings/InstanceUrlSection";
import { InstanceVersionSection } from "@/components/settings/InstanceVersionSection";
import { AuditLogSection } from "@/ee/components/AuditLogSection";
import { BrandingSection } from "@/ee/components/BrandingSection";
import { LicenseSection } from "@/ee/components/LicenseSection";
import { SignInMovesPanel } from "@/ee/components/SignInMovesPanel";
import { SsoSection } from "@/ee/components/SsoSection";
import { useSamlSettings, useSsoSettings } from "@/ee/hooks/SsoHooks";
import { SearchIndexSection } from "@/components/settings/SearchIndexSection";
import { SettingsCard } from "@/components/settings/SettingsCard";
import type { SettingsSection } from "@/components/settings/SettingsNav";
import { SignInProvidersPanel } from "@/components/settings/SignInProvidersPanel";
import { InstanceTemplatesSection } from "@/components/templates/InstanceTemplatesSection";
import { TemplateRolesSection } from "@/components/templates/TemplateRolesSection";
import { TeamSection } from "@/components/team/TeamSection";
import { useHasInstancePermission, useIsInstanceOwner } from "@/hooks/AccessHooks";
import { useFetchSettings } from "@/hooks/AuthHooks";
import { answered } from "@/lib/queryAnswered";

// The version reads its own endpoint, so it shows whether or not the instance settings load.
const InstancePanel = () => {
  const query = useFetchSettings();
  const { data: settings, isPending, error } = query;
  const readsAudit = useHasInstancePermission("audit:read");
  const owner = useIsInstanceOwner();
  return (
    <>
      <InstanceVersionSection />
      {isPending && (
        <SettingsCard id="instance" title="Address">
          <LoadingDisplay />
        </SettingsCard>
      )}
      {error && (
        <SettingsCard id="instance" title="Address">
          <ErrorDisplay error={error} />
        </SettingsCard>
      )}
      {settings && <InstanceUrlSection settings={settings} />}
      {/* The cards under the address wait for it, so it never lands above them and pushes them down. */}
      {answered(query) && (
        <>
          <LicenseSection />
          <BrandingSection />
          <AuditLogSection />
          {readsAudit && <AuditChainSection />}
          <BackupsSection />
          <ImageScansSection />
          <PlayTracesSection />
          {owner && <PrivateNetworkTargetsSection />}
          <FailedEventsSection />
          {owner && <SearchIndexSection />}
          {owner && <SpeechServiceSection />}
          <ArchivedWorkspacesSection />
          <InstanceAccessSection section="instance" />
        </>
      )}
    </>
  );
};

// One loader until the providers and single sign-on are both in, so neither lands above the other and the Access card.
const SignInPanel = () => {
  const query = useFetchSettings();
  const { data: settings, error } = query;
  const oidc = useSsoSettings();
  const saml = useSamlSettings();
  const loading = !answered(query) || !answered(oidc) || !answered(saml);
  return (
    <>
      {loading && <LoadingDisplay />}
      {!loading && error && (
        <SettingsCard id="sign-in" title="Sign-in providers">
          <ErrorDisplay error={error} />
        </SettingsCard>
      )}
      {!loading && settings && <SignInProvidersPanel settings={settings} />}
      {!loading && <SsoSection />}
      {!loading && <InstanceAccessSection section="sign-in" />}
    </>
  );
};

interface InstanceSettingsContentProps {
  section: SettingsSection;
  // Sign-in providers opens its Move sign-ins page instead of the providers.
  moving?: boolean;
}

// No permission gate here: the Settings page only selects a section the viewer may open. Connectors keeps Access in a tab;
// Instance and Sign-in place theirs once their own cards are in.
export const InstanceSettingsContent = ({ section, moving = false }: InstanceSettingsContentProps) => (
  <>
    {section === "instance" && <InstancePanel />}
    {section === "sign-in" && !moving && <SignInPanel />}
    {section === "sign-in" && moving && <SignInMovesPanel />}
    {section === "connectors" && <ConnectorsSettingsPanel />}
    {section === "dns" && <TrialSettingsSection />}
    {section === "dns" && <GatewaysSection />}
    {section === "dns" && <TunnelsSection />}
    {section === "team" && <TeamSection />}
    {section === "templates" && <InstanceTemplatesSection />}
    {section === "templates" && <TemplateRolesSection />}
    {!["connectors", "instance", "sign-in"].includes(section) && <InstanceAccessSection section={section} />}
  </>
);
