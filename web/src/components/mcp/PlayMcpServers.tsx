import { MCP_SERVERS_COST } from "@nexul/client-core/mcpServers";

import { ComposerSection } from "@/components/autoplay/ComposerControls";
import { Switch } from "@/components/ui/switch";
import { useFetchMcpServers, useSetPlayMcpServers } from "@/hooks/McpServerHooks";
import type { Play } from "@/models/Play";

interface PlayMcpServersProps {
  play: Play;
  disabled: boolean;
}

// The servers this play's runs may use; each switch saves by itself. A removed one stays listed until it is unticked.
export const PlayMcpServers = ({ play, disabled }: PlayMcpServersProps) => {
  const { data } = useFetchMcpServers(play.workspace_id);
  const save = useSetPlayMcpServers(play.workspace_id, play.id);
  const ticks = data?.ticks.filter((t) => t.play_id === play.id) ?? [];
  const ticked = save.isPending ? save.variables : ticks.map((t) => t.server_id);
  const removed = ticks.filter((t) => !data?.servers.some((s) => s.id === t.server_id));
  const rows = [
    ...(data?.servers ?? []).map((s) => ({ id: s.id, name: s.name, note: s.problem === "" ? s.host : `${s.host} · ${s.problem}` })),
    ...removed.map((t) => ({ id: t.server_id, name: t.name, note: "Removed. Untick it, or this play will not start." })),
  ];
  const toggle = (id: string, on: boolean) => save.mutate(on ? [...ticked, id] : ticked.filter((t) => t !== id));
  if (rows.length === 0) return null;

  return (
    <ComposerSection title="MCP servers">
      <ul className="max-w-md divide-y divide-border">
        {rows.map((row) => (
          <li key={row.id}>
            <label className="flex min-h-11 items-center justify-between gap-4 text-sm">
              <span className="min-w-0">
                {row.name}
                <span className="block text-xs break-words text-muted-foreground">{row.note}</span>
              </span>
              <Switch checked={ticked.includes(row.id)} disabled={disabled || save.isPending} onCheckedChange={(on) => toggle(row.id, on)} />
            </label>
          </li>
        ))}
      </ul>
      <p className="max-w-prose text-xs text-pretty text-muted-foreground">{MCP_SERVERS_COST}</p>
    </ComposerSection>
  );
};
