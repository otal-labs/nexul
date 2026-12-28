import { WorkflowIcon } from "lucide-react";
import { useState } from "react";

import type { Pipeline } from "@nexul/client-core/pipelines";

import { ActionButton } from "@/components/action/ActionButton";
import { StartPipelineDialog } from "@/components/pipeline/StartPipelineDialog";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import type { Ticket } from "@/models/Ticket";

interface StartPipelineMenuProps {
  pipelines: Pipeline[];
  ticket: Ticket;
}

// Holds the pick itself, so one left open when a teammate starts a pipeline goes with the menu and never opens again by itself.
export const StartPipelineMenu = ({ pipelines, ticket }: StartPipelineMenuProps) => {
  const [picked, setPicked] = useState("");
  const starting = pipelines.find((p) => p.id === picked);

  return (
    <div className="px-2">
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <ActionButton permission="plays:run" projectId={ticket.project_id} verb="run plays" variant="outline" size="sm" className="h-7 text-xs" icon={WorkflowIcon}>
            Start a pipeline
          </ActionButton>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="w-64">
          {pipelines.map((p) => (
            <DropdownMenuItem key={p.id} onSelect={() => setPicked(p.id)}>
              <span className="truncate">{p.name}</span>
            </DropdownMenuItem>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
      {starting && <StartPipelineDialog pipeline={starting} ticketId={ticket.id} onClose={() => setPicked("")} />}
    </div>
  );
};
