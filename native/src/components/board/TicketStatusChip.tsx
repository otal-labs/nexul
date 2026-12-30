import { useRouter } from "expo-router";
import { useEffect, useRef } from "react";
import Animated, { useAnimatedStyle, useSharedValue, withSpring } from "react-native-reanimated";

import { StatusKind } from "@nexul/client-core/boardStage";

import { TicketFieldChip } from "@/components/board/TicketFieldChip";
import { StatusGlyph } from "@/components/StatusGlyph";
import { settle, useReducedMotion } from "@/lib/motion";
import type { BoardStatus } from "@/models/Status";
import type { Ticket } from "@/models/Ticket";

// The glyph pops once when the ticket moves while it is open, never as the screen opens.
const MovedGlyph = ({ kind }: { kind: StatusKind }) => {
  const reduced = useReducedMotion();
  const scale = useSharedValue(1);
  const shown = useRef(kind);
  useEffect(() => {
    if (shown.current === kind) return;
    shown.current = kind;
    if (reduced) return;
    scale.set(0.8);
    scale.set(withSpring(1, settle));
  }, [kind, reduced, scale]);
  const style = useAnimatedStyle(() => ({ transform: [{ scale: scale.get() }] }));
  return (
    <Animated.View style={style}>
      <StatusGlyph kind={kind} />
    </Animated.View>
  );
};

export const TicketStatusChip = ({ ticket, status }: { ticket: Ticket; status: BoardStatus | undefined }) => {
  const router = useRouter();
  return (
    <TicketFieldChip
      ticket={ticket}
      permission="tickets:write"
      verb="change a ticket's status"
      name="Change status"
      reads={`Status, ${status?.name ?? "none"}`}
      label={status?.name ?? "Status"}
      leading={<MovedGlyph kind={status?.kind ?? StatusKind.Backlog} />}
      onPress={() =>
        router.push({
          pathname: "/board/status-picker",
          params: { ticketId: ticket.id, projectId: ticket.project_id, currentStatusId: ticket.status },
        })
      }
    />
  );
};
