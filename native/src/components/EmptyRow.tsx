import { Text } from "@/components/ui/text";

// An empty list inside a section: one muted sentence where the rows would be.
export const EmptyRow = ({ message }: { message: string }) => <Text className="px-1 py-2 text-label text-muted-foreground">{message}</Text>;
