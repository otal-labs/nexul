import { Pressable, ScrollView } from "react-native";

import { Text } from "@/components/ui/text";
import { useFetchConversations } from "@/hooks/ChatHooks";
import { useFetchTicketThreadPlays } from "@/hooks/PlayHooks";
import { useFetchTicket } from "@/hooks/TicketHooks";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { cn } from "@/lib/utils";

const MAX_PLAYS = 8;
// Past this many, each play is its name alone so more fit above the field.
const DESCRIBED_UP_TO = 3;

interface PlayMentionListProps {
  conversationId: string;
  // The words typed after "@Agent ", which narrow the list.
  query: string;
  onPick: (label: string) => void;
}

// In a ticket's thread, the ticket plays the viewer may run that start with what follows "@Agent "; anywhere else, nothing.
export const PlayMentionList = ({ conversationId, query, onPick }: PlayMentionListProps) => {
  const workspaceId = useCurrentWorkspaceId();
  const { data: conversations } = useFetchConversations(workspaceId);
  const ticketId = conversations?.find((c) => c.id === conversationId)?.ticket_id;
  const { data: ticket } = useFetchTicket(ticketId || undefined);
  const { data: plays } = useFetchTicketThreadPlays(ticket?.project_id);
  const q = query.toLowerCase();
  const matches = (plays ?? []).filter((play) => play.label.toLowerCase().startsWith(q)).slice(0, MAX_PLAYS);
  if (matches.length === 0) return null;
  const described = matches.length <= DESCRIBED_UP_TO;

  // Capped and scrolling, so a long list never pushes the field and Send behind the keyboard.
  return (
    <ScrollView
      role="list"
      aria-label="Plays to start"
      keyboardShouldPersistTaps="handled"
      className="max-h-44 grow-0 rounded-lg border border-border bg-card"
    >
      {matches.map((play, i) => (
        <Pressable
          key={play.id}
          role="button"
          aria-label={`Start ${play.label}`}
          onPress={() => onPick(play.label)}
          className={cn("min-h-12 justify-center px-3.5 py-2 active:bg-accent", i > 0 && "border-t border-border")}
        >
          <Text numberOfLines={1} className="text-body">
            {play.label}
          </Text>
          {described && play.description !== "" && (
            <Text numberOfLines={1} className="text-row text-muted-foreground">
              {play.description}
            </Text>
          )}
        </Pressable>
      ))}
    </ScrollView>
  );
};
