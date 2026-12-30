import { useLocalSearchParams, useRouter } from "expo-router";

import { Row } from "@/components/Row";
import { SheetBody } from "@/components/SheetBody";
import { SheetTitle } from "@/components/SheetTitle";
import { Bot, CalendarClock, type Glyph } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Well } from "@/components/Well";
import { useThreadName } from "@/components/chat/ThreadName";
import { useFetchScheduledMessages } from "@/hooks/ScheduledMessageHooks";
import { useAreaAccess } from "@/hooks/WorkspaceHooks";

const Mark = ({ icon }: { icon: Glyph }) => <Icon as={icon} className="size-5 text-soft-foreground" />;

// What a thread holds besides its messages. Bots shows to anyone who may read them; creating and changing one is gated on its own screen.
export const ThreadMenuSheet = () => {
  const router = useRouter();
  const { conversationId } = useLocalSearchParams<{ conversationId: string }>();
  const { name } = useThreadName(conversationId);
  const { data: scheduled } = useFetchScheduledMessages(conversationId);
  const can = useAreaAccess();
  const openBots = () => {
    router.back();
    router.push({ pathname: "/chat/bots/[id]", params: { id: conversationId } });
  };
  return (
    <SheetBody>
      <SheetTitle title={name || "Conversation"} />
      <Well className="mx-3 bg-popover-card">
        {can?.("bots") && <Row inset chevron leading={<Mark icon={Bot} />} title="Bots" onPress={openBots} />}
        <Row
          inset
          chevron
          leading={<Mark icon={CalendarClock} />}
          title="Scheduled messages"
          trailing={scheduled && scheduled.length > 0 ? String(scheduled.length) : undefined}
          onPress={() => router.replace({ pathname: "/chat/scheduled", params: { conversationId } })}
        />
      </Well>
    </SheetBody>
  );
};
