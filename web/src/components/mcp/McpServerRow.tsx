import { mcpServerStatus, needsSignIn, type McpServer } from "@nexul/client-core/mcpServers";
import { personLabel } from "@nexul/client-core/person";

import { ActionButton } from "@/components/action/ActionButton";
import { ActionSwitch } from "@/components/action/ActionSwitch";
import { RowActionsMenu } from "@/components/settings/RowActionsMenu";
import { useMcpServerActions } from "@/hooks/useMcpServerActions";
import { useStartMcpSignIn, useUpdateMcpServer } from "@/hooks/McpServerHooks";
import { usePersonLookup } from "@/hooks/PeopleHooks";
import { cn } from "@/lib/utils";

interface McpServerRowProps {
  server: McpServer;
  playCount: number;
  onTools: () => void;
}

// One server: where it is, what of it runs may use, and its switch, which a run going on now meets at its next call.
export const McpServerRow = ({ server, playCount, onTools }: McpServerRowProps) => {
  const update = useUpdateMcpServer();
  const signIn = useStartMcpSignIn();
  const lookup = usePersonLookup(server.workspace_id);
  const actions = useMcpServerActions(server, playCount);
  const status = mcpServerStatus(server);

  return (
    <li className="flex items-center gap-3 px-4 py-2.5">
      <div className="min-w-0 flex-1">
        <p className="flex min-w-0 items-baseline gap-2">
          <span className="truncate text-sm font-medium">{server.name}</span>
          <span className="technical truncate text-xs text-muted-foreground">{server.host}</span>
        </p>
        <p className={cn("text-xs text-pretty", status.needsLook ? "text-foreground" : "text-muted-foreground")}>
          {status.text}
          {server.signed_in_by && <span className="text-muted-foreground"> · as the account {personLabel(lookup(server.signed_in_by))} signed in with</span>}
          <span className="text-muted-foreground">{playCount === 1 ? " · 1 play" : ` · ${playCount} plays`}</span>
        </p>
      </div>
      {needsSignIn(server) && (
        <ActionButton permission="plays:servers" verb="sign in to MCP servers" size="sm" disabled={signIn.isPending} onClick={() => signIn.mutate(server.id)}>
          Sign in
        </ActionButton>
      )}
      {server.tools && !needsSignIn(server) && (
        <ActionButton permission="plays:servers" verb="choose an MCP server's tools" variant={server.to_review > 0 ? "default" : "outline"} size="sm" onClick={onTools}>
          {server.to_review > 0 ? "Look at tools" : "Tools"}
        </ActionButton>
      )}
      <ActionSwitch
        permission="plays:servers"
        verb="switch MCP servers on and off"
        checked={server.enabled}
        disabled={update.isPending}
        aria-label={`Let runs use ${server.name}`}
        onCheckedChange={(enabled) => update.mutate({ id: server.id, patch: { enabled } })}
      />
      <RowActionsMenu subject={server.name} actions={actions} />
    </li>
  );
};
