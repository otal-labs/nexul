import CircleCheckBig from "lucide-react-native/icons/circle-check-big";
import { Pressable, View } from "react-native";

import { pullRequestsPhrase, type ShippedTicket } from "@nexul/client-core/shipped";

import { RelativeTime } from "@/components/RelativeTime";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";

interface ShippedTicketRowProps {
  ticket: ShippedTicket;
  first: boolean;
  onPress: (() => void) | undefined;
}

// The web's row: the done mark, the title and when it shipped, then the key and its pull requests.
export const ShippedTicketRow = ({ ticket, first, onPress }: ShippedTicketRowProps) => {
  const prs = pullRequestsPhrase(ticket.pull_requests);
  return (
    <Pressable
      role="button"
      disabled={!onPress}
      onPress={onPress}
      className={cn("min-h-14 flex-row gap-3 px-4 py-3 active:bg-accent", !first && "border-t border-border")}
    >
      <Icon as={CircleCheckBig} size={16} className="mt-0.5 text-success" />
      <View className="min-w-0 flex-1 gap-1">
        <View className="flex-row items-baseline gap-2">
          <Text numberOfLines={2} className="min-w-0 flex-1 text-body">
            {ticket.title}
          </Text>
          <Text className="font-mono text-xs text-muted-foreground">
            <RelativeTime iso={ticket.shipped_at} />
          </Text>
        </View>
        <Text numberOfLines={2} className="font-mono text-xs text-muted-foreground">
          {[ticket.key || "Ticket", prs].filter(Boolean).join(" · ")}
        </Text>
      </View>
    </Pressable>
  );
};
