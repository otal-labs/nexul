import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";

// The ember pill for an unread count, the same as the bar's; quiet in a channel, where it counts talk and not something sent to you.
export const UnreadBadge = ({ count, quiet = false }: { count: number; quiet?: boolean }) => (
  <Text
    aria-label={`${count} unread`}
    className={cn(
      "min-w-[22px] overflow-hidden rounded-full px-1.5 text-center text-micro font-semibold leading-[22px]",
      quiet ? "bg-secondary text-soft-foreground" : "bg-brand text-brand-foreground",
    )}
  >
    {count > 99 ? "99+" : count}
  </Text>
);
