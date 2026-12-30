import { Text } from "@/components/ui/text";

// Each day opens with its name, centred.
export const ChatDayDivider = ({ label }: { label: string }) => (
  <Text role="heading" className="px-5 pt-5 text-center text-row font-medium text-muted-foreground">
    {label}
  </Text>
);
