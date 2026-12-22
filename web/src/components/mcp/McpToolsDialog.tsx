import { useState } from "react";

import type { McpServer } from "@nexul/client-core/mcpServers";

import { McpToolRow } from "@/components/mcp/McpToolRow";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { useSaveMcpTools } from "@/hooks/McpServerHooks";
import { toolChoices } from "@/models/McpServer";

interface McpToolsDialogProps {
  server: McpServer;
  onClose: () => void;
}

// A server's tools as it words them, for a person to read before any agent does. The dialog keeps the texts it opened
// with: one that changes meanwhile is refused on save, not taken as read.
export const McpToolsDialog = ({ server: opened, onClose }: McpToolsDialogProps) => {
  const [server] = useState(opened);
  const [choices, setChoices] = useState(() => toolChoices(opened));
  const save = useSaveMcpTools();
  const tools = [...(server.tools ?? [])].sort((a, b) => Number(a.state === "seen") - Number(b.state === "seen"));
  const on = choices.filter((c) => c.on).length;

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>Tools of {server.name}</DialogTitle>
          <DialogDescription>
            {server.name} wrote these texts, and agents read them as you see them here. Switch on what runs may use. A tool that is new or changes later stays off until someone looks.
          </DialogDescription>
        </DialogHeader>
        <ul className="inset-focus max-h-[55vh] divide-y divide-border overflow-y-auto border-y border-border pr-2" tabIndex={0} aria-label={`${server.name}'s tools`}>
          {tools.map((tool) => (
            <McpToolRow
              key={tool.name}
              tool={tool}
              on={choices.some((c) => c.name === tool.name && c.on)}
              onToggle={(next) => setChoices((all) => all.map((c) => (c.name === tool.name ? { ...c, on: next } : c)))}
            />
          ))}
        </ul>
        {server.left_out > 0 && <p className="text-xs text-muted-foreground">{server.left_out} left out: too long to read, or not a usable tool.</p>}
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button type="button" disabled={save.isPending} onClick={() => save.mutate({ id: server.id, tools: choices }, { onSuccess: onClose })}>
            {on === 0 ? "Save with none on" : `Save with ${on} on`}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
};
