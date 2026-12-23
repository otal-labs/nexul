import type { McpServer } from "@nexul/client-core/mcpServers";

import { useStartMcpSignIn } from "@/hooks/McpServerHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";

// Leaves the app for a server's own sign-in page, which sends the person back to /login/mcp-server. A server that names
// another authorization server than before gets its typed client secret only once the person agrees.
export const useMcpSignIn = () => {
  const { mutateAsync, isPending } = useStartMcpSignIn();
  const { open: confirm } = useConfirmationDialog();

  const start = async (server: Pick<McpServer, "id" | "name">, agreed?: string): Promise<void> => {
    // A refusal is the hook's toast.
    const answer = await mutateAsync({ id: server.id, ...(agreed && { agreed }) }).catch(() => undefined);
    if (answer?.url) {
      window.location.assign(answer.url);
      return;
    }
    if (!answer?.moved_to) return;
    const ok = await confirm({
      title: `${server.name} signs people in somewhere else now`,
      message: `It was ${answer.moved_from}, and is now ${answer.moved_to}. Going on gives that address the client secret. Go on only if you know it changed.`,
      confirmLabel: "Sign in there",
      destructive: true,
    });
    if (ok) await start(server, answer.moved_to);
  };

  return { start, pending: isPending };
};
