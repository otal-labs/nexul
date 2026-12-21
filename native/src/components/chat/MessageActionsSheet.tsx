import { useLocalSearchParams, useRouter } from "expo-router";
import { useState } from "react";

import { ticketAction } from "@nexul/client-core/messageTicket";

import { SheetBody } from "@/components/SheetBody";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { SheetTitle } from "@/components/SheetTitle";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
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

  return (
    <SheetBody className="gap-4 px-5">
      <SheetTitle title={confirming ? "Delete this message?" : own ? "Your message" : "Message"} className="px-0 pb-0" />
      {message && (
        <Text className="rounded-md bg-surface-2 px-3 py-2.5 text-body leading-[22px]" numberOfLines={4}>
          {message.body}
        </Text>
      )}
      {!message && <Text className="text-body leading-[22px] text-muted-foreground">This message is gone.</Text>}
      {message && confirming && (
        <Text className="text-body leading-[22px] text-muted-foreground">
          It is removed for everyone in this conversation and cannot be brought back.
        </Text>
      )}
      {remove.error && <ErrorDisplay error={remove.error} className="px-0" />}
      {message && !confirming && ticket === "open" && (
        <Button variant={own ? "outline" : "default"} onPress={openTicket}>
          <Text>Open ticket</Text>
        </Button>
      )}
      {message && !confirming && ticket === "create" && (
        <Button variant={own ? "outline" : "default"} onPress={createTicket}>
          <Text>Create ticket</Text>
        </Button>
      )}
      {message && own && !confirming && (
        <>
          <Button onPress={edit}>
            <Text>Edit</Text>
          </Button>
          <Button variant="outline" onPress={() => setConfirming(true)}>
            <Text>Delete</Text>
          </Button>
        </>
      )}
      {message && confirming && (
        <>
          <Button variant="destructive" aria-busy={remove.isPending} onPress={() => remove.mutate(messageId, { onSuccess: () => router.back() })}>
            <Text>{remove.isPending ? "Deleting…" : "Delete message"}</Text>
          </Button>
          <Button variant="outline" disabled={remove.isPending} onPress={() => router.back()}>
            <Text>Keep message</Text>
          </Button>
        </>
      )}
      {(!message || (!own && !confirming)) && (
        <Button variant="outline" onPress={() => router.back()}>
          <Text>{message ? "Cancel" : "Close"}</Text>
        </Button>
      )}
    </SheetBody>
  );
};
