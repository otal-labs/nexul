import { GitHubSecretSection } from "@/components/settings/GitHubSecretSection";
import { OAuthProviderSection } from "@/components/settings/OAuthProviderSection";
import type { InstanceSettings } from "@/models/User";

// One card per provider, each with its own state and actions; two short cards needed no tab row above them.
export const SignInProvidersPanel = ({ settings }: { settings: InstanceSettings }) => (
  <>
    {!!settings.github_oauth_lost_client_id && <GitHubSecretSection clientId={settings.github_oauth_lost_client_id} />}
    <OAuthProviderSection provider="discord" settings={settings} />
    <OAuthProviderSection provider="google" settings={settings} />
  </>
);
