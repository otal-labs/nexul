import { z } from "zod";

export const Provider = {
  GitHub: "github",
  Google: "google",
  Discord: "discord",
} as const;

// The optional, owner-configurable sign-in providers (ADR 0040); GitHub is set up by bootstrap, not here.
export type OptionalProvider = "google" | "discord";

export type Provider = (typeof Provider)[keyof typeof Provider];

export interface User {
  id: string;
  login: string;
  name: string;
  avatar_url: string;
  first_login_done: boolean;
  created_at: string;
  // The optional manual profile override; omitted from the JSON entirely when unset, hence optional not nullable.
  display_name?: string;
  avatar_override_url?: string;
  // The IANA zone the apps last reported; reminders at a fixed hour use it.
  timezone?: string;
}

// One provider account attached to the user; the provider's own id never leaves the server.
export interface Identity {
  provider: Provider;
  login: string;
  name: string;
  // The name others know the account by; empty for Google, whose login is an email.
  username: string;
  avatar_url: string;
  created_at: string;
}

// A Discord login is the email the allowlist matches, so the username shows instead.
export const identityAccount = (identity: Identity): string => {
  if (identity.provider === "github") return `@${identity.username || identity.login}`;
  return identity.username || identity.login;
};

// A Google or Discord login is an email, which reads wrong behind an "@".
export const loginHandle = (login: string): string => (login.includes("@") ? login : `@${login}`);

export const providerLabel: Record<Provider, string> = { github: "GitHub", google: "Google", discord: "Discord" };

// A provider this build has no mark for (the dev login) is left out rather than drawn blank.
export const knownProviders = (providers: readonly string[] | undefined): Provider[] =>
  (providers ?? []).filter((provider): provider is Provider => provider in providerLabel);

// The one rule for which avatar to show: the manual override if set, else the provider-sourced one.
export const effectiveAvatar = (user: User): string => user.avatar_override_url || user.avatar_url;

// The same rule for the name: the chosen display name, else the provider's name, else the login.
export const userLabel = (user: User): string => user.display_name || user.name || user.login;

export interface MeResponse {
  user: User;
  needs_owner_wizard: boolean;
  needs_first_login_wizard: boolean;
  // Every permission the user holds in at least one workspace: what instance-level areas are checked against.
  instance_permissions: string[];
  // Whether they own the default workspace: the instance Owner, the one who sets instance areas' rules.
  instance_owner: boolean;
}

export interface InstanceSettings {
  instance_url: string;
  settings_version: number;
  oauth_callback: string;
  // Set only while the server can't read the GitHub App's secret, after a restore without its old auth secret.
  github_oauth_lost_client_id?: string;
  // The client ID is public, the secret is never sent — only whether one is stored.
  google_oauth_client_id?: string;
  google_oauth_callback?: string;
  google_oauth_configured?: boolean;
  discord_oauth_client_id?: string;
  discord_oauth_callback?: string;
  discord_oauth_configured?: boolean;
}

export interface ConnectionToken {
  token: string;
  instance_url: string;
  mcp_url?: string;
  settings_version: number;
  expires_at: string;
}

export interface PersonalAccessToken {
  id: string;
  user_id: string;
  name: string;
  prefix: string;
  created_at: string;
  last_used_at?: string | null;
  revoked_at?: string | null;
  // Set when the token was minted for a paired computer's MCP connection.
  computer_id?: string;
  // Set when an MCP client got the token by signing in; the name is the one the client registered.
  oauth_client_id?: string;
  // The MCP tools a call with this token waits on its owner's approval for; absent from an older server.
  ask_tools?: string[];
  // The projects the token is held to; empty or absent reaches every project its owner can.
  project_ids?: string[];
}

export type SessionClient = "browser" | "desktop" | "phone";

// One signed-in device; `current` flags the session the listing request itself came in on.
export interface Session {
  id: string;
  user_id: string;
  client: SessionClient;
  platform: string;
  label: string;
  ip: string;
  created_at: string;
  last_active_at: string;
  expires_at: string;
  current: boolean;
}

// A fresh phone connect code; `host` is what the QR link names, `code` reads XXXX-XXXX-XXXX.
export interface ConnectCode {
  code: string;
  host: string;
  expires_at: string;
}

export interface MintPATResponse {
  token: string;
  id: string;
  name: string;
  prefix: string;
  created_at: string;
}

export const InstanceURLFormSchema = z.object({
  instance_url: z.string().url("Enter a valid URL, e.g. https://deploy.example.com"),
});

export type InstanceURLFormData = z.infer<typeof InstanceURLFormSchema>;

export interface BootstrapStatus {
  configured: boolean;
  // True while no user has logged in yet: the stored GitHub App may be replaced from /setup.
  reconfigurable?: boolean;
  // False while the server has no GitHub App or can't read its secret, though configured may be true: GitHub signs nobody in.
  github_configured?: boolean;
  google_configured?: boolean;
  discord_configured?: boolean;
  // No user exists yet, so a setup pass can still unlock the first-run screens.
  setup_open?: boolean;
  // Stored by the domain step; empty until then.
  instance_url?: string;
  // Desktop install: first run keeps localhost and skips the domain step.
  local?: boolean;
  // This address can use passkeys: https, or localhost.
  passkeys?: boolean;
  // The repository permissions the server's own manifest asks for, by GitHub's key.
  github_permissions?: Record<string, "read" | "write">;
}

export interface BootstrapResponse {
  instance_url: string;
  settings_version: number;
  client_id: string;
  configured: boolean;
}

export const InstanceBootstrapFormSchema = z.object({
  instance_url: z.string().url("Enter a valid URL, e.g. https://deploy.example.com"),
  client_id: z.string().trim().min(1, "Client ID is required"),
  client_secret: z.string().trim().min(1, "Client secret is required"),
  app_slug: z
    .string()
    .trim()
    .min(1, "App slug is required")
    .refine((v) => !/^\d+$/.test(v), "That's the numeric App ID. Enter the slug from your App's URL, github.com/apps/<slug>."),
});

export type InstanceBootstrapFormData = z.infer<typeof InstanceBootstrapFormSchema>;

// A first setup needs both values; editing an enabled provider may leave the secret blank to keep the stored one.
export const oauthProviderFormSchema = (editing: boolean) =>
  z
    .object({
      client_id: z.string().trim().min(1, "Client ID is required"),
      client_secret: z.string().trim(),
    })
    .refine((v) => editing || v.client_secret !== "", {
      message: "Client secret is required",
      path: ["client_secret"],
    });

export const OAuthProviderFormSchema = oauthProviderFormSchema(false);

// Per-provider copy only; the flow (enable with both values, edit, disable) is identical.
export const oauthProviderCopy: Record<
  Provider,
  { label: string; console: string; idPlaceholder: string; secretPlaceholder: string }
> = {
  github: {
    label: "GitHub",
    console: "Make a new client secret on the App's page on GitHub, or find the old one",
    idPlaceholder: "Iv23liAbCdEfGhIjKlMn",
    secretPlaceholder: "The App's client secret",
  },
  google: {
    label: "Google",
    console: "Create an OAuth client (Web application) in Google Cloud Console",
    idPlaceholder: "1234567890-abc.apps.googleusercontent.com",
    secretPlaceholder: "GOCSPX-…",
  },
  discord: {
    label: "Discord",
    console: "Create an application in the Discord Developer Portal (OAuth2 → General)",
    idPlaceholder: "123456789012345678",
    secretPlaceholder: "Client secret from the OAuth2 page",
  },
};

export type OAuthProviderFormData = z.infer<typeof OAuthProviderFormSchema>;

export const PATNameFormSchema = z.object({
  name: z.string().trim().min(1, "Token name is required"),
  project_ids: z.array(z.string()),
});

export type PATNameFormData = z.infer<typeof PATNameFormSchema>;
