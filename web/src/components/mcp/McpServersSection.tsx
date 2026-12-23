import { useSearchParams } from "react-router";

import { ActionButton } from "@/components/action/ActionButton";
import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { McpServerForm } from "@/components/mcp/McpServerForm";
import { McpServerRow } from "@/components/mcp/McpServerRow";
import { McpToolsDialog } from "@/components/mcp/McpToolsDialog";
import { useAddMcpServer, useFetchMcpServers } from "@/hooks/McpServerHooks";
import { useMcpSignIn } from "@/hooks/useMcpSignIn";
import { useFormDialog } from "@/hooks/useFormDialog";
import { McpServerFormSchema, mcpServerFormValues, mcpServerInputOf, type McpServerFormData } from "@/models/McpServer";
import { useWorkspaceStore } from "@/stores/workspaceStore";

// The workspace's MCP servers outside Nexul, which a play ticks in its own settings.
export const McpServersSection = () => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const { data, error, isPending } = useFetchMcpServers(workspaceId);
  const add = useAddMcpServer(workspaceId);
  const signIn = useMcpSignIn();
  const { open } = useFormDialog();
  // A person back from a server's sign-in page lands on its tools.
  const [params, setParams] = useSearchParams();
  const reviewing = params.get("mcp") ?? undefined;
  const setReviewing = (id: string | undefined) =>
    setParams(
      (now) => {
        now.delete("mcp");
        if (id) now.set("mcp", id);
        return now;
      },
      { replace: true },
    );
  const server = data?.servers.find((s) => s.id === reviewing);

  const onAdd = () =>
    void open<McpServerFormData>({
      title: "Add an MCP server",
      description: "Every play that ticks it acts there as one account: the key's, or the one you sign in with. What its runs send leaves Nexul, and what it answers reaches the agent as outside text.",
      schema: McpServerFormSchema,
      okLabel: "Connect",
      formOptions: { defaultValues: mcpServerFormValues },
      form: (
        <McpServerForm
          onSave={async (data) => {
            const added = await add.mutateAsync(mcpServerInputOf(data));
            if (!added.sign_in) {
              setReviewing(added.id);
              return;
            }
            void signIn.start(added);
          }}
        />
      ),
    });

  return (
    <section aria-labelledby="mcp-servers" className="pt-10">
      <div className="flex flex-wrap items-start justify-between gap-3 px-4 pb-3">
        <div className="min-w-0">
          <h2 id="mcp-servers" className="text-base font-semibold">
            MCP servers
          </h2>
          <p className="text-sm text-muted-foreground">Tools outside Nexul for the plays that tick them. Nexul holds the key or sign-in and passes each call on.</p>
        </div>
        <ActionButton permission="plays:servers" verb="add MCP servers" variant="outline" onClick={onAdd}>
          Add server
        </ActionButton>
      </div>
      <div className="border-y border-border">
        {isPending && <LoadingDisplay label="Loading MCP servers…" />}
        {error && <ErrorDisplay error={error} title="Couldn't load MCP servers." />}
        {data && data.servers.length === 0 && <EmptyRow>No MCP servers yet.</EmptyRow>}
        {data && data.servers.length > 0 && (
          <ul className="divide-y divide-border">
            {data.servers.map((s) => (
              <McpServerRow key={s.id} server={s} playCount={data.ticks.filter((t) => t.server_id === s.id).length} onTools={() => setReviewing(s.id)} />
            ))}
          </ul>
        )}
      </div>
      {server?.tools && <McpToolsDialog key={server.id} server={server} onClose={() => setReviewing(undefined)} />}
    </section>
  );
};
