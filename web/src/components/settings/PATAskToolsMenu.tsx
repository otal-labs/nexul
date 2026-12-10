import { ChevronDownIcon, ShieldQuestionIcon } from "lucide-react";

import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuCheckboxItem, DropdownMenuContent, DropdownMenuLabel, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { useListPATs, useSetAskTools } from "@/hooks/AuthHooks";
import type { PersonalAccessToken } from "@/models/User";

// The tools a call with this token waits on its owner's approval for, one tick each; each tick saves the whole list.
export const PATAskToolsMenu = ({ token }: { token: PersonalAccessToken }) => {
  const { data } = useListPATs();
  const set = useSetAskTools(token.id);
  const askable = data?.askable_tools ?? [];
  const always = data?.always_asked ?? [];
  const asked = token.ask_tools ?? [];
  const label = asked.length === 0 ? "Ask first" : `Asks before ${asked.length}`;
  const toggle = (tool: string) => set.mutate(asked.includes(tool) ? asked.filter((t) => t !== tool) : [...asked, tool]);
  if (askable.length === 0) return null;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" size="sm" className="gap-1 text-muted-foreground" aria-label={`Ask-first tools of ${token.name}: ${label}`}>
          <ShieldQuestionIcon className="size-3.5" aria-hidden />
          {label}
          <ChevronDownIcon className="size-3.5" aria-hidden />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="max-h-80 w-64 overflow-y-auto">
        <DropdownMenuLabel className="text-xs font-normal text-muted-foreground">
          A call to a ticked tool, or to a tool doing its work (stack_create with deploy for stack_deploy), waits for you to approve it in the web
          app&apos;s Inbox. Ticking any also asks before the tools that run code or start an agent elsewhere: {always.join(", ")}. This token then works
          only with MCP.
        </DropdownMenuLabel>
        {askable.map((tool) => (
          <DropdownMenuCheckboxItem
            key={tool}
            checked={asked.includes(tool) || (asked.length > 0 && always.includes(tool))}
            disabled={set.isPending || (asked.length > 0 && always.includes(tool))}
            onCheckedChange={() => toggle(tool)}
            // Stays open, so several tools change in one visit.
            onSelect={(event) => event.preventDefault()}
            className="font-mono text-xs"
          >
            {tool}
          </DropdownMenuCheckboxItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
};
