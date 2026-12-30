import { personLabel } from "@nexul/client-core/person";
import { TicketRole, type TicketPersonRef } from "@nexul/client-core/ticketPeople";

import { Chip } from "@/components/Chip";
import { PersonAvatar } from "@/components/PersonAvatar";
import { CircleUser } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useTicketPersonLookup } from "@/hooks/PeopleHooks";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";

const ROLES: Record<TicketRole, string> = { developer: "Developer", tester: "Tester" };

// A ticket role's holder; one nobody holds is named as missing, and a tester is told apart from the developer in words.
export const TicketPersonChip = ({ role, holder }: { role: TicketRole; holder: TicketPersonRef }) => {
  const person = useTicketPersonLookup(useCurrentWorkspaceId())(holder);
  const name = personLabel(person);
  return (
    <>
      {holder.key === "" && <Chip ghost leading={<Icon as={CircleUser} className="size-4 text-muted-foreground" />} label={ROLES[role]} aria-label={`${ROLES[role]}, no one`} />}
      {holder.key !== "" && (
        <Chip leading={<PersonAvatar person={person} size={20} />} label={name} aria-label={`${ROLES[role]}, ${name}`}>
          {role === TicketRole.Tester && <Text className="text-label text-muted-foreground">tester</Text>}
        </Chip>
      )}
    </>
  );
};
