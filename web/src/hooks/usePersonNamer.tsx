import { personLabel } from "@nexul/client-core/person";

import { useSeesTeam } from "@/hooks/AccessHooks";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useFetchWorkspacePeople } from "@/hooks/PeopleHooks";
import { useFetchTeam } from "@/hooks/TeamHooks";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { personName } from "@/utils/TeamUtility";

// Names an account, by id or login, from the Team, or from the workspace's people for a viewer the server refuses the
// Team; someone outside the viewer's view stays unnamed.
export const usePersonNamer = () => {
  const seesTeam = useSeesTeam();
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const { data: team } = useFetchTeam(seesTeam);
  const { data: me } = useFetchMe();
  const { data: people } = useFetchWorkspacePeople(me && !seesTeam ? workspaceId : undefined);
  return (id: string): string => {
    const person = team?.people.find((candidate) => candidate.id === id || candidate.login === id);
    if (person) return personName(person);
    const colleague = people?.find((candidate) => candidate.user_id === id || candidate.login === id);
    if (colleague) return personLabel(colleague);
    if (id === me?.user.id) return "you";
    return "another member";
  };
};

// Who started a deploy or job: an account id (with ":mcp" when an agent acted for it) by name, any other word as written.
export const useActorNamer = () => {
  const nameOf = usePersonNamer();
  return (by: string | undefined): string | undefined => {
    if (!by) return undefined;
    const id = by.replace(/:mcp$/, "");
    const name = nameOf(id);
    const who = name === "another member" && !/^[0-9a-f]{8}-[0-9a-f]{4}-/i.test(id) ? id : name;
    return by.endsWith(":mcp") ? `${who} via MCP` : who;
  };
};
