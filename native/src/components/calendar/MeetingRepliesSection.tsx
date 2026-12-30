import { useState } from "react";

import { groupReplies, type Meeting, type Reply } from "@nexul/client-core/calendar";
import { personLabel } from "@nexul/client-core/person";

import { REPLY_MARK } from "@/components/calendar/MeetingChips";
import { PersonAvatar } from "@/components/PersonAvatar";
import { Row } from "@/components/Row";
import { Button } from "@/components/ui/button";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
import { usePersonLookup } from "@/hooks/PeopleHooks";
import { cn } from "@/lib/utils";

const ANSWER: Record<Reply, string> = { accepted: "Accepted", declined: "Declined", pending: "No reply" };

const FIRST = 8;

// Everyone invited, those who come first, each with their answer.
export const MeetingRepliesSection = ({ meeting }: { meeting: Meeting }) => {
  const [all, setAll] = useState(false);
  const person = usePersonLookup(meeting.workspace_id);
  const { accepted, declined, pending } = groupReplies(meeting);
  const invitees = [...accepted, ...pending, ...declined];
  if (invitees.length === 0) return null;
  const hidden = all ? 0 : invitees.length - FIRST;
  return (
    <Well title="Invited" trailing={`${accepted.length} of ${invitees.length} accepted`}>
      {(all ? invitees : invitees.slice(0, FIRST)).map(({ user_id: id, reply }) => (
        <Row
          key={id}
          inset
          aria-label={`${personLabel(person(id))}, ${ANSWER[reply]}`}
          leading={<PersonAvatar person={person(id)} size={24} />}
          title={personLabel(person(id))}
          trailing={<Icon as={REPLY_MARK[reply].icon} className={cn("size-[18px]", REPLY_MARK[reply].ink)} />}
        />
      ))}
      {hidden > 0 && (
        <Button variant="ghost" size="sm" className="ml-9 self-start" onPress={() => setAll(true)}>
          <Text className="text-muted-foreground">{`${hidden} more`}</Text>
        </Button>
      )}
    </Well>
  );
};
