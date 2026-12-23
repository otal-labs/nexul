import type { ReactNode } from "react";
import { useNavigate } from "react-router";

import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { TabUnderline } from "@/components/ActiveIndicator";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { cn } from "@/lib/utils";

const STACK_TABS = ["overview", "deploys", "jobs", "vulnerabilities", "database", "logs", "errors", "settings"] as const;

export type StackTab = (typeof STACK_TABS)[number];

const tabLabels: Record<StackTab, string> = { overview: "Overview", deploys: "Deploys", jobs: "Jobs", vulnerabilities: "Vulnerabilities", database: "Database", logs: "Logs", errors: "Errors", settings: "Settings" };

interface StackTabsProps {
  stackId: string;
  active: StackTab;
  // Container logs and app errors carry secrets, so they are read with stacks:logs rather than the stack's own bit.
  showLogs: boolean;
  showDatabase: boolean;
  deployCount: number | undefined;
  // The open tab's one control (the deploy list's filter), right-aligned on the tab row so the tab needs no title of its own.
  trailing?: ReactNode;
}

// The daily views first, configuration last; each tab is a path segment so a link can land on it.
export const StackTabs = ({ stackId, active, showLogs, showDatabase, deployCount, trailing }: StackTabsProps) => {
  const navigate = useNavigate();
  const wsPath = useWorkspacePath();
  const tabs = STACK_TABS.filter((tab) => (showLogs || (tab !== "logs" && tab !== "errors")) && (showDatabase || tab !== "database"));
  return (
    <Tabs value={active} onValueChange={(tab) => navigate(wsPath(`/stacks/${stackId}${tab === "overview" ? "" : `/${tab}`}`))}>
      <div className="relative">
        <TabsList
          variant="line"
          aria-label="Stack"
          className={cn(
            "relative isolate w-full justify-start overflow-x-auto overflow-y-hidden scrollbar-none border-b border-border p-0",
            !!trailing && "pr-36",
          )}
        >
          <TabUnderline />
          {tabs.map((tab) => (
            <TabsTrigger key={tab} value={tab} className="flex-none gap-1.5 px-3 after:hidden">
              {tabLabels[tab]}
              {tab === "deploys" && !!deployCount && (
                <span className="font-mono text-xs text-muted-foreground tabular-nums">{deployCount}</span>
              )}
            </TabsTrigger>
          ))}
        </TabsList>
        {!!trailing && <div className="absolute inset-y-0 right-0 flex items-center pb-px">{trailing}</div>}
      </div>
    </Tabs>
  );
};
