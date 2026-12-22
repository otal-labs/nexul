import { useEffect, useRef } from "react";
import { Link, useLocation, useNavigate, useParams, useSearchParams } from "react-router";

import { SignedOutFrame } from "@/components/auth/SignedOutFrame";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Button } from "@/components/ui/button";
import { useOpenPreview } from "@/hooks/PreviewHooks";
import { useSessionStore } from "@/stores/sessionStore";
import { useSignInReturnStore } from "@/stores/signInReturnStore";

// A preview that asks for a sign-in sends its visitors here; signed out, they sign in first and come back.
export const PreviewSignInPage = () => {
  const { containerId = "" } = useParams();
  const [params] = useSearchParams();
  const { pathname, search } = useLocation();
  const navigate = useNavigate();
  const isLoggedIn = useSessionStore((s) => s.isLoggedIn);
  const keep = useSignInReturnStore((s) => s.keep);
  const { mutate, isError } = useOpenPreview();
  // A pass opens the preview once, so the effect must ask for only one; StrictMode runs it twice in dev.
  const sent = useRef(false);
  const host = params.get("host") ?? "";
  const to = params.get("to") ?? "/";
  const asked = params.get("asked") ?? "";

  useEffect(() => {
    // Kept for a stale sign-in too, which the server refuses and the app answers by asking for a new one.
    keep(`${pathname}${search}`);
    if (!isLoggedIn) {
      navigate("/login", { replace: true });
      return;
    }
    if (sent.current) return;
    sent.current = true;
    mutate({ containerId, host, to, asked });
  }, [isLoggedIn, keep, navigate, pathname, search, mutate, containerId, host, to, asked]);

  return (
    <SignedOutFrame card>
      {!isError && <LoadingDisplay />}
      {isError && (
        <div className="space-y-4 text-center">
          <h1 className="text-lg font-semibold tracking-tight">You can&apos;t open this preview</h1>
          <p className="text-sm text-muted-foreground">Your account can&apos;t read the stack it belongs to, or the preview is gone.</p>
          <Button asChild variant="outline">
            <Link to="/">Go to Nexul</Link>
          </Button>
        </div>
      )}
    </SignedOutFrame>
  );
};
