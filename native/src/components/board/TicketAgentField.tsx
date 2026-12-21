import { useRouter } from "expo-router";
import Bot from "lucide-react-native/icons/bot";
import ChevronDown from "lucide-react-native/icons/chevron-down";
import { View } from "react-native";
import { useCSSVariable } from "uniwind";

import { ActionButton } from "@/components/action/ActionButton";
import { Text } from "@/components/ui/text";
import { useActionState } from "@/hooks/useActionState";
import { cn } from "@/lib/utils";
import type { Ticket } from "@/models/Ticket";

// The play acting on the ticket as the button that opens the agent picker; a role that can't run plays still reads it.
export const TicketAgentField = ({ ticket, agent }: { ticket: Ticket; agent: string | undefined }) => {
  const router = useRouter();
  const [muted] = useCSSVariable(["--color-muted-foreground"]);
  const action = useActionState({ permission: "plays:run", projectId: ticket.project_id });
  const label = (
    <>
      <Bot size={16} color={String(muted)} />
      <Text numberOfLines={1} className={cn("shrink text-sm", !agent && "text-muted-foreground")}>
        {agent ?? "None"}
      </Text>
    </>
  );
  return (
    <>
      {action.state === "hidden" && <View className="flex-row items-center gap-2">{label}</View>}
      {action.state !== "hidden" && (
        <ActionButton
          permission="plays:run"
          projectId={ticket.project_id}
          verb="assign a ticket to an agent"
          name="Change agent"
          variant="outline"
          size="sm"
          className="-my-1 min-h-11 shrink"
          aria-label={`Agent, ${agent ?? "None"}${action.state === "live" ? ". Change" : ""}`}
          onPress={() => router.push({ pathname: "/board/agent-picker", params: { ticketId: ticket.id } })}
        >
          {label}
          {action.state === "live" && <ChevronDown size={14} color={String(muted)} />}
        </ActionButton>
      )}
    </>
  );
};
