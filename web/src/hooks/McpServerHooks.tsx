import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import type { McpServer, McpServerList, McpServerTick } from "@nexul/client-core/mcpServers";
import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { useChange } from "@/hooks/useChange";
import { followEach, type LiveFollower } from "@/lib/live";
import type { McpServerInput, McpServerPatch, McpSignInBack, McpToolChoice } from "@/models/McpServer";

const getMcpServersKey = "mcpServers";

export const useFetchMcpServers = (workspaceId: string) =>
  useQuery({
    queryKey: [getMcpServersKey, workspaceId],
    queryFn: async () => (await api.get<McpServerList>(`/api/workspaces/${workspaceId}/mcp-servers`)).data,
    enabled: workspaceId !== "",
    meta: { workspaceId },
  });

// A refusal is the form's to show: the server says why the address or key did not work.
export const useAddMcpServer = (workspaceId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("plays:servers", async (input: McpServerInput) => (await api.post<McpServer>(`/api/workspaces/${workspaceId}/mcp-servers`, input)).data),
    onSuccess: () => client.invalidateQueries({ queryKey: [getMcpServersKey] }),
  });
};

export const useUpdateMcpServer = () =>
  useChange({
    mutationFn: requires("plays:servers", async ({ id, patch }: { id: string; patch: McpServerPatch }) => (await api.patch<McpServer>(`/api/mcp-servers/${id}`, patch)).data),
    refresh: [[getMcpServersKey]],
  });

export const useSaveMcpTools = () =>
  useChange({
    mutationFn: requires("plays:servers", async ({ id, tools }: { id: string; tools: McpToolChoice[] }) => (await api.put<McpServer>(`/api/mcp-servers/${id}/tools`, { tools })).data),
    refresh: [[getMcpServersKey]],
    done: "Tools saved",
  });

// A server that does not answer is its own state, said as the toast, not a failed request.
export const useCheckMcpServer = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("plays:servers", async (id: string) => (await api.post<McpServer>(`/api/mcp-servers/${id}/check`)).data),
    onSuccess: async (server) => {
      await client.invalidateQueries({ queryKey: [getMcpServersKey] });
      if (server.last_error === "") {
        toast.success(server.to_review > 0 ? `${server.name} answered, with ${server.to_review} to look at` : `${server.name} answered`);
        return;
      }
      toast.error(`${server.name} ${server.last_error}`);
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useRemoveMcpServer = () =>
  useChange({
    mutationFn: requires("plays:servers", async (id: string) => api.delete(`/api/mcp-servers/${id}`)),
    refresh: [[getMcpServersKey]],
    done: "MCP server removed",
  });

// The page to sign in on, or that the server names another authorization server than its typed secret was given for.
export interface McpSignInStart {
  url?: string;
  moved_from?: string;
  moved_to?: string;
}

export const useStartMcpSignIn = () =>
  useMutation({
    mutationFn: requires("plays:servers", async ({ id, agreed = "" }: { id: string; agreed?: string }) => (await api.post<McpSignInStart>(`/api/mcp-servers/${id}/sign-in`, { agreed })).data),
    onError: (error) => toast.error(errorMessage(error)),
  });

export const useFinishMcpSignIn = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("plays:servers", async (back: McpSignInBack) => (await api.post<McpServer>("/api/mcp-servers/sign-in", back)).data),
    onSuccess: () => client.invalidateQueries({ queryKey: [getMcpServersKey] }),
  });
};

export const useSetPlayMcpServers = (workspaceId: string, playId: string) =>
  useChange({
    mutationFn: requires("plays:write", async (serverIds: string[]) =>
      (await api.put<McpServerTick[]>(`/api/workspaces/${workspaceId}/mcp-servers/plays/${playId}`, { server_ids: serverIds })).data,
    ),
    refresh: [[getMcpServersKey]],
  });

export const mcpServersFollower: LiveFollower = {
  "play.mcp_servers_changed": ({ workspace_id }: { workspace_id: string }, { client }) => client.invalidateQueries({ queryKey: [getMcpServersKey, workspace_id] }),
  // A server is used as whoever signed in only while they may use the workspace.
  ...followEach(
    ["workspace.member.added", "workspace.member.removed", "account.disabled", "account.reactivated", "account.removed", "account.restored"],
    (_payload: unknown, { client }) => client.invalidateQueries({ queryKey: [getMcpServersKey] }),
  ),
};
