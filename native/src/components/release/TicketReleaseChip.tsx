import { useRouter } from "expo-router";

import { Chip } from "@/components/Chip";
import { Milestone } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { useFetchTicketRelease } from "@/hooks/ReleaseHooks";

// The release a ticket is in, opening it; putting a ticket in a release stays on the web.
export const TicketReleaseChip = ({ ticketId }: { ticketId: string }) => {
  const router = useRouter();
  const { data: release } = useFetchTicketRelease(ticketId);
  if (!release) return null;
  return (
    <Chip
      role="link"
      aria-label={`Open release ${release.name}`}
      leading={<Icon as={Milestone} className="size-4 text-muted-foreground" />}
      label={release.name}
      onPress={() => router.push(`/board/release/${release.id}`)}
    />
  );
};
