import type { McpTool } from "@nexul/client-core/mcpServers";

import { Badge } from "@/components/ui/badge";
import { Switch } from "@/components/ui/switch";

interface McpToolRowProps {
  tool: McpTool;
  on: boolean;
  onToggle: (on: boolean) => void;
}

// One tool as an agent will read it: its title, whole description and inputs, folded only once they were read. A changed
// one shows both texts.
export const McpToolRow = ({ tool, on, onToggle }: McpToolRowProps) => {
  const inputs = JSON.stringify(tool.input_schema, null, 2);
  const inputsBefore = tool.before && JSON.stringify(tool.before.input_schema, null, 2);

  return (
    <li className="grid grid-cols-[minmax(0,1fr)_auto] gap-x-4 gap-y-1.5 py-3">
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        <span className="technical min-w-0 font-medium break-all">{tool.name}</span>
        {tool.state === "new" && <Badge variant="secondary">New</Badge>}
        {tool.state === "changed" && <Badge variant="secondary">Changed</Badge>}
      </div>
      <Switch checked={on} onCheckedChange={onToggle} aria-label={`Let runs use ${tool.name}`} />
      <div className="col-span-full min-w-0 space-y-1.5 text-sm">
        {tool.before && (
          <div className="space-y-1">
            <p className="text-xs font-medium text-muted-foreground">Before</p>
            {tool.before.title && <p className="break-words text-muted-foreground">Title: {tool.before.title}</p>}
            <p className="break-words whitespace-pre-wrap text-muted-foreground">{tool.before.description || "No description"}</p>
            <p className="text-xs font-medium text-muted-foreground">Now</p>
          </div>
        )}
        {tool.title && <p className="break-words">Title: {tool.title}</p>}
        <p className="break-words whitespace-pre-wrap">{tool.description || "No description"}</p>
        <details className="text-xs text-muted-foreground" open={tool.state !== "seen"}>
          <summary className="inset-focus w-fit cursor-pointer rounded-sm py-1 hover:text-foreground">What it takes</summary>
          {inputsBefore && inputsBefore !== inputs && <pre className="technical mt-1 max-h-48 overflow-y-auto rounded-md bg-muted/60 p-2 break-words whitespace-pre-wrap">{`Before: ${inputsBefore}`}</pre>}
          <pre className="technical mt-1 max-h-48 overflow-y-auto rounded-md bg-muted/60 p-2 break-words whitespace-pre-wrap">{inputs}</pre>
        </details>
      </div>
    </li>
  );
};
