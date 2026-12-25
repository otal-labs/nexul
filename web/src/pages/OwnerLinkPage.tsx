import { useEffect, useState } from "react";
import { Link, useLocation, useNavigate } from "react-router";

import { errorMessage } from "@/api/client";
import { SignedOutFrame } from "@/components/auth/SignedOutFrame";
import { SignedOutHeader } from "@/components/auth/SignedOutHeader";
import { InlineNotice } from "@/components/InlineNotice";
import { Button } from "@/components/ui/button";
import { useRedeemOwnerLink } from "@/hooks/AuthHooks";
import { useSessionStore } from "@/stores/sessionStore";

// Opens from the link `nexul server owner-link` prints. The button uses the link up, never the visit: mail and chat fetch links.
export const OwnerLinkPage = () => {
  const { hash, pathname } = useLocation();
  const navigate = useNavigate();
  const login = useSessionStore((s) => s.login);
  // Read once, then taken out of the address, so the browser's history doesn't keep it.
  const [token] = useState(() => hash.slice(1));
  const redeem = useRedeemOwnerLink();

  useEffect(() => {
    if (hash) window.history.replaceState(null, "", pathname);
  }, [hash, pathname]);

  const signIn = () =>
    redeem.mutate(token, {
      onSuccess: (data) => {
        login(data.token);
        navigate("/", { replace: true });
      },
    });

  return (
    <SignedOutFrame card>
      <SignedOutHeader title="Sign in as Owner" subtitle={token ? "This link works once." : undefined} />
      {!token && (
        <InlineNotice title="This link isn't complete" className="mt-6">
          Copy all of it, or make a new one on the server.
        </InlineNotice>
      )}
      {redeem.error != null && (
        <InlineNotice title="Couldn't sign you in" className="mt-6">
          {errorMessage(redeem.error)}
        </InlineNotice>
      )}
      <div className="mt-6 grid gap-2">
        {token && (
          <Button type="button" size="lg" className="w-full" loading={redeem.isPending} onClick={signIn}>
            Sign in
          </Button>
        )}
        <Button asChild size="lg" variant="ghost" className="w-full">
          <Link to="/login">Other ways to sign in</Link>
        </Button>
      </div>
    </SignedOutFrame>
  );
};
