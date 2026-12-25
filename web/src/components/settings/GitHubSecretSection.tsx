import { OAuthProviderForm } from "@/components/settings/OAuthProviderForm";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsStatus } from "@/components/settings/SettingsStatus";
import { oauthProviderCopy } from "@/models/User";

// GitHub sign-in has no card while it works: its App is set at first run. This takes its secret again once it is lost.
export const GitHubSecretSection = ({ clientId }: { clientId: string }) => (
  <SettingsCard
    id="github-sign-in"
    title="GitHub sign-in"
    description={`This server can't read the GitHub App's client secret any more, so nobody can sign in with GitHub. ${oauthProviderCopy.github.console}.`}
    aside={<SettingsStatus tone="muted">Off</SettingsStatus>}
  >
    <OAuthProviderForm provider="github" clientId={clientId} secretLost />
  </SettingsCard>
);
