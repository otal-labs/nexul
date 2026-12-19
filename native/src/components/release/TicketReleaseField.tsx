import { useRouter } from "expo-router";
import ChevronRight from "lucide-react-native/icons/chevron-right";
import { Pressable } from "react-native";

import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useFetchTicketRelease } from "@/hooks/ReleaseHooks";

// The release a ticket is in, opening it; putting a ticket in a release stays on the web.
export const TicketReleaseField = ({ ticketId }: { ticketId: string }) => {
  const router = useRouter();
  const { data: release } = useFetchTicketRelease(ticketId);
  if (release === undefined) return null;
  if (release === null) return <Text className="text-sm text-muted-foreground">None</Text>;
  return (
    <Pressable
      role="link"
      aria-label={`Open release ${release.name}`}
      onPress={() => router.push(`/board/release/${release.id}`)}
      className="min-h-11 shrink flex-row items-center justify-end gap-1.5"
    >
      <Text numberOfLines={1} className="shrink text-sm">
        {release.name}
      </Text>
      <Icon as={ChevronRight} size={16} className="text-muted-foreground" />
    </Pressable>
  );
};
