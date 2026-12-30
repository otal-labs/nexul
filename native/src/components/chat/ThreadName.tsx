import { View } from "react-native";

import { conversationLabel, type Conversation, type DMLabelContext } from "@nexul/client-core/chat";

import { Text } from "@/components/ui/text";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useFetchConversations } from "@/hooks/ChatHooks";
import { usePersonLookup } from "@/hooks/PeopleHooks";
import { useFetchProject } from "@/hooks/ProjectHooks";
import { useFetchTicket } from "@/hooks/TicketHooks";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { ticketKey } from "@/models/Ticket";

const kindLine = (conversation: Conversation): string => {
  const people = conversation.participant_ids?.length ?? 0;
  if (conversation.kind === "dm") return people > 2 ? `${people} people` : "Direct message";
  if (conversation.kind === "doc_thread") return "Doc thread";
  if (conversation.kind === "ticket_thread") return "Ticket thread";
  if (conversation.private) return people === 1 ? "Private, 1 person" : `Private, ${people} people`;
  return conversation.kind === "channel" ? "Channel" : "";
};

// Reads the list cache, so a thread opened from the list or an Inbox link gets the same name.
export const useThreadName = (conversationId: string): { name: string; kind: string } => {
  const workspaceId = useCurrentWorkspaceId();
  const { data: conversations } = useFetchConversations(workspaceId);
  const { data: me } = useFetchMe(true);
  const resolvePerson = usePersonLookup(workspaceId);
  const conversation = conversations?.find((c) => c.id === conversationId);
  const { data: ticket } = useFetchTicket(conversation?.ticket_id);
  const { data: project } = useFetchProject(ticket?.project_id);
  if (!conversation) return { name: "", kind: "" };
  if (ticket) return { name: ticket.title, kind: `${ticketKey(ticket, project?.prefix)} thread` };
  const dmCtx: DMLabelContext = { currentUserId: me?.user.id, resolvePerson };
  const label = conversation.doc_title || conversationLabel(conversation, dmCtx);
  const kind = kindLine(conversation);
  return { name: label, kind: kind === label ? "" : kind };
};

// The middle of a thread's header: its name over what it is.
export const ThreadName = ({ name, kind }: { name: string; kind: string }) => (
  <View accessible={name !== ""} role="heading" className="max-w-full items-center">
    <Text numberOfLines={1} maxFontSizeMultiplier={1.3} className="text-label font-semibold">
      {name}
    </Text>
    {kind !== "" && (
      <Text numberOfLines={1} maxFontSizeMultiplier={1.3} className="text-row text-muted-foreground">
        {kind}
      </Text>
    )}
  </View>
);
