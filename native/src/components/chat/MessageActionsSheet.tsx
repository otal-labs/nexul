import { useLocalSearchParams, useRouter } from "expo-router";
import { useState } from "react";
import { View } from "react-native";

import { ticketAction } from "@nexul/client-core/messageTicket";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Row } from "@/components/Row";
import { SheetBody } from "@/components/SheetBody";
import { SheetTitle } from "@/components/SheetTitle";
import { Button } from "@/components/ui/button";
import { FilePenLine, Ticket, Trash2 } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useDeleteMessage, useFetchMessages } from "@/hooks/ChatHooks";
import { useTicketProjects } from "@/hooks/useTicketProjects";
import { useMessageEditStore } from "@/stores/messageEditStore";

type MessageActionsParams = { conversationId: string; messageId: string; mode?: "delete" };

// Any message offers its ticket; your own adds Edit, and Delete, which asks first because the message is gone for everyone.
export const MessageActionsSheet = () => {
  const router = useRouter();
  const { conversationId, messageId, mode } = useLocalSearchParams<MessageActionsParams>();
  const { data: messages } = useFetchMessages(conversationId);
  const message = messages?.find((m) => m.id === messageId && !m.deleted_at);
  const { data: me } = useFetchMe(true);
  const own = message?.author_kind === "user" && message.author_id === me?.user.id;
  const mayFile = useTicketProjects().length > 0;
  const ticket = message && ticketAction(message, mayFile);
  const [confirming, setConfirming] = useState(mode === "delete");
  const startEditing = useMessageEditStore((s) => s.start);
  const remove = useDeleteMessage(conversationId);

  const edit = () => {
    if (!message) return;
    startEditing({ conversationId, messageId, body: message.body });
    router.back();
  };
  const openTicket = () => {
    router.back();
    router.push(`/board/ticket/${message?.ticket_id}`, { withAnchor: true });
  };
  const createTicket = () => router.replace({ pathname: "/chat/message-ticket", params: { conversationId, messageId } });
  const listed = message && !confirming && (own || !!ticket);

  return (
    <SheetBody>
      <SheetTitle title={confirming ? "Delete this message?" : own ? "Your message" : "Message"} className="pb-1" />
      <View className="gap-4">
        {message && (
          <Text className="px-5 text-body text-muted-foreground" numberOfLines={confirming ? 4 : 2}>
            {message.body}
          </Text>
        )}
        {!message && <Text className="px-5 text-body text-muted-foreground">This message is gone.</Text>}
        {message && confirming && (
          <Text className="px-5 text-body text-soft-foreground">It is removed for everyone in this conversation and cannot be brought back.</Text>
        )}
        {remove.error && <ErrorDisplay error={remove.error} />}
        {listed && (
          <Well className="mx-3 bg-popover-card">
            {ticket === "open" && <Row inset leading={<Icon as={Ticket} className="size-5 text-soft-foreground" />} title="Open ticket" onPress={openTicket} />}
            {ticket === "create" && <Row inset leading={<Icon as={Ticket} className="size-5 text-soft-foreground" />} title="Create ticket" onPress={createTicket} />}
            {own && <Row inset leading={<Icon as={FilePenLine} className="size-5 text-soft-foreground" />} title="Edit" onPress={edit} />}
            {own && <Row inset leading={<Icon as={Trash2} className="size-5 text-destructive" />} title="Delete" onPress={() => setConfirming(true)} />}
          </Well>
        )}
        {message && confirming && (
          <View className="gap-2.5 px-5">
            <Button variant="destructive" aria-busy={remove.isPending} onPress={() => remove.mutate(messageId, { onSuccess: () => router.back() })}>
              <Text>{remove.isPending ? "Deleting…" : "Delete message"}</Text>
            </Button>
            <Button variant="outline" disabled={remove.isPending} onPress={() => router.back()}>
              <Text>Keep message</Text>
            </Button>
          </View>
        )}
        {(!message || (!own && !confirming)) && (
          <Button variant="outline" className="mx-5" onPress={() => router.back()}>
            <Text>{message ? "Cancel" : "Close"}</Text>
          </Button>
        )}
      </View>
    </SheetBody>
  );
};
