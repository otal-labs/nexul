import { useRouter } from "expo-router";
import { View } from "react-native";

import type { LinkedTicket } from "@nexul/client-core/ticketLinks";

import { LinkedTicketRow } from "@/components/board/LinkedTicketRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { SettingsCard } from "@/components/SettingsCard";
import { ticketQuery } from "@/hooks/TicketHooks";
import { useFetchTicketLinkSet } from "@/hooks/TicketLinkHooks";
import { useReadAhead } from "@/lib/readAhead";

interface LinkGroupProps {
  title: string;
  tickets: LinkedTicket[];
  onOpen: (id: string) => void;
}

const LinkGroup = ({ title, tickets, onOpen }: LinkGroupProps) => (
  <SettingsCard title={title}>
    {tickets.map((t, i) => (
      <LinkedTicketRow key={t.id} ticket={t} first={i === 0} onOpen={onOpen} />
    ))}
  </SettingsCard>
);

// The ticket this one is a sub-ticket of, and its own sub-tickets with how many are done; nothing when it has neither.
export const TicketSubTicketsSection = ({ ticketId }: { ticketId: string }) => {
  const router = useRouter();
  const { data: links, error } = useFetchTicketLinkSet(ticketId);
  const readAhead = useReadAhead();
  const open = (id: string) => {
    readAhead(ticketQuery.options(id, ""));
    router.push(`/board/ticket/${id}`);
  };
  const done = links?.children.filter((t) => t.done).length ?? 0;
  return (
    <View className="gap-5">
      {error && <ErrorDisplay error={error} className="px-0" />}
      {links?.parent && <LinkGroup title="Parent" tickets={[links.parent]} onOpen={open} />}
      {links && links.children.length > 0 && (
        <LinkGroup title={`Sub-tickets · ${done} of ${links.children.length} done`} tickets={links.children} onOpen={open} />
      )}
    </View>
  );
};
