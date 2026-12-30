import { Text } from "@/components/ui/text";

// The ember pill for an unread count, the same as the bar's.
export const UnreadBadge = ({ count }: { count: number }) => (
  <Text
    aria-label={`${count} unread`}
    className="min-w-[22px] overflow-hidden rounded-full bg-brand px-1.5 text-center text-micro font-semibold leading-[22px] text-brand-foreground"
  >
    {count > 99 ? "99+" : count}
  </Text>
);
