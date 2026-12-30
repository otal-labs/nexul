import { useState, type ReactNode } from "react";
import Animated, { FadeIn } from "react-native-reanimated";

import { Row } from "@/components/Row";
import { ChevronDown, ChevronRight } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";

interface TicketFoldProps {
  title: string;
  sub?: string | undefined;
  count?: number;
  leading: ReactNode;
  // What the row says aloud, when its title and second line alone don't.
  label?: string;
  children: ReactNode;
}

// Something rarely read, as one row inside a well; what is under it is built when it is opened.
export const TicketFold = ({ title, sub, count, leading, label, children }: TicketFoldProps) => {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Row
        inset
        aria-expanded={open}
        aria-label={label ?? [title, count, sub].filter((part) => part !== undefined).join(", ")}
        leading={leading}
        title={title}
        sub={sub}
        trailing={
          <>
            {count !== undefined && <Text className="text-row tabular-nums text-muted-foreground">{count}</Text>}
            <Icon as={open ? ChevronDown : ChevronRight} className="size-4 text-faint" />
          </>
        }
        onPress={() => setOpen((v) => !v)}
      />
      {open && <Animated.View entering={FadeIn.duration(180)}>{children}</Animated.View>}
    </>
  );
};
