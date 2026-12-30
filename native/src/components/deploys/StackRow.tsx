import { deployOutcome } from "@nexul/client-core/deployOutcome";
import { memo } from "react";
import { Pressable } from "react-native";

import { Dot } from "@/components/Dot";
import { Row } from "@/components/Row";
import { Text } from "@/components/ui/text";
import { When } from "@/components/When";
import type { LatestDeploy } from "@/hooks/StackHooks";
import { formatCalendarTime } from "@/lib/time";
import { cn } from "@/lib/utils";
import type { Stack } from "@/models/Stack";

interface StackRowProps {
  stack: Stack;
  latest: LatestDeploy | undefined;
  dot: string;
  onOpen: (id: string) => void;
}

// What a row says aloud: the machine the eye finds on the stack's page, and the state a dot only colours.
const spoken = (stack: Stack, state: string, since: string | undefined) => [stack.name, stack.machine, state, since && formatCalendarTime(since)].filter(Boolean).join(", ");

// A stack that is as it should be: its name with the version that runs, and since when.
const StackRowView = ({ stack, latest, dot, onOpen }: StackRowProps) => (
  <Pressable role="button" aria-label={spoken(stack, latest ? `${deployOutcome(latest.status)} ${latest.title ?? ""}`.trim() : "No deploys", latest?.created_at)} onPress={() => onOpen(stack.id)} className="min-h-12 flex-row items-center gap-3 px-6 pr-5 active:bg-accent">
    <Dot className={dot} />
    <Text numberOfLines={1} className="min-w-0 flex-1 text-body font-medium tracking-[-0.2px]">
      {stack.name}
      {latest?.title && <Text className="text-label font-normal text-muted-foreground">{`  ${latest.title}`}</Text>}
    </Text>
    {latest && <When iso={latest.created_at} />}
  </Pressable>
);

export const StackRow = memo(StackRowView);

interface AttentionRowProps extends Omit<StackRowProps, "latest"> {
  reason: string;
  since: string | undefined;
  first: boolean;
  last: boolean;
}

// A stack to look at, with why. The well is drawn row by row, so a long one is still a list that mounts what shows.
const AttentionRowView = ({ stack, dot, reason, since, first, last, onOpen }: AttentionRowProps) => (
  <Row
    inset
    aria-label={spoken(stack, reason, since)}
    leading={<Dot className={dot} />}
    title={stack.name}
    sub={reason}
    trailing={since && <When iso={since} />}
    onPress={() => onOpen(stack.id)}
    className={cn("mx-4 bg-card", first && "rounded-t-xl pt-3", last && "mb-2 rounded-b-xl pb-3")}
  />
);

export const AttentionRow = memo(AttentionRowView);
