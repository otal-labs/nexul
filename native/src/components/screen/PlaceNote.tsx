import { Text } from "@/components/ui/text";

// One quiet line under a place's name, for what the name leaves open: whose it is, how many, until when.
export const PlaceNote = ({ parts }: { parts: (string | false | undefined)[] }) => {
  const line = parts.filter(Boolean).join(" · ");
  if (line === "") return null;
  return <Text className="px-5 pb-3 pt-1 text-label text-muted-foreground">{line}</Text>;
};
