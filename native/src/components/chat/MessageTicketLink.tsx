import { useRouter } from "expo-router";
import { Pressable } from "react-native";

import { Ticket as TicketIcon } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";
import type { Message } from "@/models/Chat";

// The ticket made from a message, by key and title as the thread's list names it; a viewer who may not read it gets no name, and no link.
export const MessageTicketLink = ({ message, className }: { message: Pick<Message, "ticket_id" | "ticket_key" | "ticket_title">; className?: string }) => {
  const router = useRouter();
  const { ticket_id: id, ticket_title: title } = message;
  if (!id || !title) return null;
  const key = message.ticket_key || id;
  return (
    <Pressable
      role="link"
      aria-label={`Ticket ${key} ${title}`}
      onPress={() => router.push(`/board/ticket/${id}`, { withAnchor: true })}
      className={cn("min-h-11 max-w-full flex-row items-center gap-1.5 self-start rounded-md border border-input px-2.5 py-1.5 active:bg-accent", className)}
    >
      <Icon as={TicketIcon} className="size-3.5 text-muted-foreground" />
      <Text className="font-mono text-xs text-muted-foreground">{key}</Text>
      <Text numberOfLines={1} className="min-w-0 shrink text-xs text-muted-foreground">
        {title}
      </Text>
    </Pressable>
  );
};
