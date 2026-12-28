import { useState } from "react";

import { Tabs, TabsContent, TabsList } from "@/components/ui/tabs";
import { BrowserTab } from "@/components/BrowserTab";
import { EmptyRow } from "@/components/EmptyRow";
import { TeamWorkspacePanel } from "@/components/team/TeamWorkspacePanel";
import type { TeamPerson, TeamWorkspace } from "@/models/Team";

interface TeamWorkspaceTabsProps {
  person: TeamPerson;
  workspaces: TeamWorkspace[];
}

// One tab per workspace the person is in, like a browser's tab strip.
export const TeamWorkspaceTabs = ({ person, workspaces }: TeamWorkspaceTabsProps) => {
  const [selected, setSelected] = useState<string>();
  const tabs = person.workspaces.flatMap((membership) => {
    const workspace = workspaces.find((candidate) => candidate.id === membership.workspace_id);
    return workspace ? [{ workspace, membership }] : [];
  });
  const active = tabs.find((tab) => tab.workspace.id === selected) ?? tabs[0];
  const removed = person.status === "removed";

  return (
    <Tabs value={active?.workspace.id ?? ""} onValueChange={setSelected} className="min-h-0 flex-1 gap-0">
      <div className="flex items-end gap-1 border-b border-border px-6">
        <TabsList variant="line" aria-label="Workspaces" className="h-auto min-w-0 justify-start gap-0.5 overflow-x-auto overflow-y-hidden scrollbar-none p-0">
          {tabs.map(({ workspace }) => (
            <BrowserTab key={workspace.id} value={workspace.id} pending={false}>
              <span className="max-w-60 truncate" title={workspace.name}>
                {workspace.name}
              </span>
            </BrowserTab>
          ))}
        </TabsList>
      </div>
      {tabs.length === 0 && (
        <div className="px-6 py-4">
          <EmptyRow>{removed ? "Restore the account to give it workspace access." : "Not a member of any workspace you can see."}</EmptyRow>
        </div>
      )}
      {tabs.map(({ workspace, membership }) => (
        <TabsContent key={workspace.id} value={workspace.id} className="min-h-0 overflow-y-auto px-6 py-4">
          <TeamWorkspacePanel person={person} workspace={workspace} membership={membership} />
        </TabsContent>
      ))}
    </Tabs>
  );
};
