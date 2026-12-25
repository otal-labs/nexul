import { useEffect, useRef } from "react";
import { Link, useNavigate, useSearchParams } from "react-router";
import { useMutation } from "@tanstack/react-query";

import { requires } from "@nexul/client-core/requires";

import { api, errorMessage, joinAPIURL } from "@/api/client";
import { PasskeySignInButton } from "@/components/auth/PasskeySignInButton";
import { ProviderButton } from "@/components/auth/ProviderButton";
import { SignedOutFrame } from "@/components/auth/SignedOutFrame";
import { SignedOutHeader } from "@/components/auth/SignedOutHeader";
import { OwnerPasskeyEntry } from "@/ee/components/OwnerPasskeyEntry";
import { SsoSignInButton } from "@/ee/components/SsoSignInButton";
import { usePublicSso } from "@/ee/hooks/SsoHooks";
import { InlineNotice } from "@/components/InlineNotice";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { useProductName } from "@/ee/hooks/useProductName";
import { useBootstrapStatus } from "@/hooks/AuthHooks";
import { passkeysSupported } from "@/lib/passkeys";
import { useSessionStore } from "@/stores/sessionStore";
import { takeSignInReturn } from "@/stores/signInReturnStore";
import { signInErrorMessage } from "@/models/SignInError";
import type { Provider } from "@/models/User";

const subtitle = (ssoOnly: boolean, githubAlone: boolean): string => {
  if (ssoOnly) return "Sign in with your company account.";
  return githubAlone ? "Sign in with your GitHub account." : "Use the account you were invited with.";
};

export const LoginPage = () => {
  const [searchParams] = useSearchParams();
  const navigate = useNavigate();
  const login = useSessionStore((s) => s.login);
  const started = useRef(false);
  const { data: bootstrapStatus } = useBootstrapStatus();
  const { data: sso } = usePublicSso();
  const ssoActive = sso?.active ?? false;
  const ssoOnly = ssoActive && (sso?.only ?? false);
  const name = useProductName();
  const githubEnabled = bootstrapStatus?.github_configured !== false;
  const googleEnabled = bootstrapStatus?.google_configured ?? false;
  const discordEnabled = bootstrapStatus?.discord_configured ?? false;
  const passkeysEnabled = (bootstrapStatus?.passkeys ?? false) && passkeysSupported();
  const nothingEnabled = !githubEnabled && !googleEnabled && !discordEnabled && !ssoActive && !passkeysEnabled;

  const exchange = useMutation({
    mutationFn: requires("none", async (code: string) =>
      (await api.post<{ token: string }>("/auth/callback", { code })).data),
    onSuccess: (data) => {
      login(data.token);
      navigate(takeSignInReturn(), { replace: true });
    },
  });
  const { mutate: exchangeMutate } = exchange;

  const token = searchParams.get("token");
  const code = searchParams.get("code");
  const failure = searchParams.get("error");
  const declined = searchParams.has("declined");

  // Must run exactly once; the ref guards against StrictMode double-invoking effects in dev.
  useEffect(() => {
    if (started.current) return;
    started.current = true;
    if (token) {
      login(token);
      navigate(takeSignInReturn(), { replace: true });
      return;
    }
    if (code) exchangeMutate(code);
  }, [token, code, login, navigate, exchangeMutate]);

  const startOAuth = (provider: Provider) => {
    window.location.assign(joinAPIURL(`/auth/${provider}`));
  };

  return (
    <SignedOutFrame live card>
      {exchange.isPending && <LoadingDisplay label="Signing you in…" />}
      {!exchange.isPending && (
        <>
          <SignedOutHeader
            title={`Sign in to ${name}`}
            subtitle={subtitle(ssoOnly, githubEnabled && !googleEnabled && !discordEnabled)}
          />
          {declined && <InlineNotice tone="info" title="Invitation declined" className="mt-6">The link stays unused.</InlineNotice>}
          {failure != null && <InlineNotice title="Couldn't sign you in" className="mt-6">{signInErrorMessage(failure)}</InlineNotice>}
          {exchange.error != null && <InlineNotice title="Couldn't sign you in" className="mt-6">{errorMessage(exchange.error)}</InlineNotice>}
          {nothingEnabled && (
            <InlineNotice title="No sign-in works here" className="mt-6">
              GitHub sign-in is off on this server. If it was restored from a backup, put its old auth-secret file back and restart it. The Owner can also get in with a link: run <code>sudo nexul server owner-link</code> on the server.
            </InlineNotice>
          )}
          <div className="mt-6 grid gap-2">
            {ssoActive && <SsoSignInButton name={sso?.name ?? ""} protocol={sso?.protocol ?? "oidc"} primary />}
            {!ssoOnly && githubEnabled && <ProviderButton provider="github" primary={!ssoActive} onSelect={startOAuth} />}
            {!ssoOnly && googleEnabled && <ProviderButton provider="google" primary={!ssoActive && !githubEnabled} onSelect={startOAuth} />}
            {!ssoOnly && discordEnabled && <ProviderButton provider="discord" primary={!ssoActive && !githubEnabled && !googleEnabled} onSelect={startOAuth} />}
            {!ssoOnly && passkeysEnabled && <PasskeySignInButton />}
            {ssoOnly && passkeysEnabled && <OwnerPasskeyEntry />}
          </div>
          {bootstrapStatus?.reconfigurable && (
            <p className="mt-5 text-row text-muted-foreground">
              Sign-in failing?{" "}
              <Link to="/setup" className="underline underline-offset-4 hover:text-foreground">
                Set up the GitHub App again
              </Link>
            </p>
          )}
        </>
      )}
    </SignedOutFrame>
  );
};
