import { useRouter } from "expo-router";
import { View } from "react-native";

import { HarnessProviderMark } from "@/components/chat/HarnessProviderMark";
import { Row } from "@/components/Row";
import { cn } from "@/lib/utils";
import { handoffStateDot, handoffStateLabel, type Handoff, type Message } from "@/models/Chat";

interface HandoffRowProps {
  message: Message;
  handoff: Handoff;
}

// One handed-off agent under the reply's work line, opening its conversation.
export const HandoffRow = ({ message, handoff }: HandoffRowProps) => {
  const router = useRouter();
  const open = () =>
    router.push({
      pathname: "/chat/handoff/[id]",
      params: { id: handoff.id, conversationId: message.conversation_id, messageId: message.id },
    });
  return (
    <Row
      inset
      aria-label={`Open ${handoff.title}, ${handoffStateLabel(handoff.state)}`}
      leading={<HarnessProviderMark driver={handoff.driver} size={18} />}
      title={handoff.title}
      sub={handoff.model || undefined}
      trailing={<View className={cn("size-2 rounded-full", handoffStateDot(handoff.state))} />}
      onPress={open}
    />
  );
};
