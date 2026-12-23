import { useEffect, useRef } from "react";
import { Link, useNavigate, useSearchParams } from "react-router";

import { errorMessage } from "@/api/client";
import { SignedOutFrame } from "@/components/auth/SignedOutFrame";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Button } from "@/components/ui/button";
import { useFinishMcpSignIn } from "@/hooks/McpServerHooks";
import { useFetchWorkspaces } from "@/hooks/WorkspaceHooks";
import { mcpSignInBackOf } from "@/models/McpServer";
import { workspacePath } from "@/models/Workspace";
import { useSessionStore } from "@/stores/sessionStore";

// Where an MCP server's own sign-in page sends a person back to. The code goes on as them, so only who started a sign-in
// finishes it; signed out meanwhile, they start it again.
export const McpSignInPage = () => {
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const isLoggedIn = useSessionStore((s) => s.isLoggedIn);
  const { data: workspaces } = useFetchWorkspaces(isLoggedIn);
  const { mutate, data: server, error } = useFinishMcpSignIn();
  // A code works once, so the effect must send only one; StrictMode runs it twice in dev.
  const sent = useRef(false);
  const slug = workspaces?.find((w) => w.id === server?.workspace_id)?.slug;

  useEffect(() => {
    if (!isLoggedIn || sent.current) return;
    sent.current = true;
    mutate(mcpSignInBackOf(params));
  }, [isLoggedIn, mutate, params]);

  useEffect(() => {
    if (server && slug) navigate(workspacePath(slug, `/agent/ticket?mcp=${server.id}`), { replace: true });
  }, [navigate, server, slug]);

  const problem = isLoggedIn ? error && errorMessage(error) : "You were signed out of Nexul meanwhile. Sign in, then start this again on the Plays page.";

  return (
    <SignedOutFrame card>
      {!problem && <LoadingDisplay label="Finishing the sign-in…" />}
      {problem && (
        <div className="space-y-4 text-center">
          <h1 className="text-lg font-semibold tracking-tight">The sign-in didn&apos;t finish</h1>
          <p className="text-sm text-pretty text-muted-foreground">{problem}</p>
          <Button asChild variant="outline">
            <Link to="/">Go to Nexul</Link>
          </Button>
        </div>
      )}
    </SignedOutFrame>
  );
};
