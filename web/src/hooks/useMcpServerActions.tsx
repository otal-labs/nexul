import { z } from "zod";

import type { McpServer } from "@nexul/client-core/mcpServers";

import { McpKeyForm } from "@/components/mcp/McpKeyForm";
import type { RowAction } from "@/components/settings/RowActionsMenu";
import { useCheckMcpServer, useRemoveMcpServer, useUpdateMcpServer } from "@/hooks/McpServerHooks";
import { useMcpSignIn } from "@/hooks/useMcpSignIn";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import { useFormDialog } from "@/hooks/useFormDialog";

const manage = { permission: "plays:servers" as const };

// An MCP server row's menu: ask it for its tools again, replace its key, remove it.
export const useMcpServerActions = (server: McpServer, playCount: number): RowAction[] => {
  const { open: openForm } = useFormDialog();
  const { open: confirm } = useConfirmationDialog();
  const check = useCheckMcpServer();
  const update = useUpdateMcpServer();
  const remove = useRemoveMcpServer();
  const signIn = useMcpSignIn();

  const replaceKey = () =>
    void openForm<{ key: string }>({
      title: `Replace ${server.name}'s key`,
      description: "The old key is gone at once, and the next call uses the new one.",
      schema: z.object({ key: z.string().trim() }),
      okLabel: "Replace key",
      formOptions: { defaultValues: { key: "" } },
      form: <McpKeyForm onSave={(key) => update.mutateAsync({ id: server.id, patch: { key } })} />,
    });

  const del = async () => {
    const used = playCount === 1 ? "1 play lists it and will not start until you untick it there." : `${playCount} plays list it and will not start until you untick it there.`;
    const ok = await confirm({
      title: `Remove ${server.name}?`,
      message: `Its ${server.sign_in ? "sign-in" : "key"} and your choice of its tools are deleted.${playCount > 0 ? ` ${used}` : ""} Turning it off instead keeps both.`,
      confirmLabel: "Remove",
      destructive: true,
    });
    if (ok) remove.mutate(server.id);
  };

  return [
    { label: "Check now", ...manage, verb: "check MCP servers", disabled: check.isPending, onSelect: () => check.mutate(server.id) },
    ...(server.sign_in
      ? [{ label: "Sign in again", ...manage, verb: "sign in to MCP servers", disabled: signIn.pending, onSelect: () => void signIn.start(server) }]
      : [{ label: "Replace key", ...manage, verb: "replace an MCP server's key", onSelect: replaceKey }]),
    { label: "Remove", destructive: true, ...manage, verb: "remove MCP servers", onSelect: () => void del() },
  ];
};
