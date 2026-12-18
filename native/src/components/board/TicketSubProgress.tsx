import ListTree from "lucide-react-native/icons/list-tree";
import { View } from "react-native";

import type { SubProgress } from "@nexul/client-core/ticketLinks";

import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";

// A parent row's count of done sub-tickets, the web card's chip; a signal, never a gate on moving the parent.
export const TicketSubProgress = ({ progress }: { progress: SubProgress }) => (
  <View className="flex-row items-center gap-1">
    <Icon as={ListTree} className={cn("size-3.5", progress.done === progress.total ? "text-success" : "text-muted-foreground")} />
    <Text className="font-mono text-xs text-muted-foreground">{`${progress.done}/${progress.total}`}</Text>
  </View>
);
