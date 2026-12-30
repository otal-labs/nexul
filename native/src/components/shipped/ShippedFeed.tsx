import { LegendList } from "@legendapp/list/react-native";
import { useRouter } from "expo-router";
import { useCallback, useMemo, type ReactElement } from "react";
import { View } from "react-native";

import type { Shipped, ShippedDeploy, ShippedTicket } from "@nexul/client-core/shipped";

import { useScreenList } from "@/components/screen/Screen";
import { SectionHead } from "@/components/SectionHead";
import { ShippedDeployRow } from "@/components/shipped/ShippedDeployRow";
import { ShippedTicketRow } from "@/components/shipped/ShippedTicketRow";
import { Text } from "@/components/ui/text";
import { useOpenTicket } from "@/hooks/useOpenTicket";
import { useAreaAccess } from "@/hooks/WorkspaceHooks";

type ShippedRow =
  | { kind: "head"; key: string; title: string; total: number; rule: boolean }
  | { kind: "ticket"; key: string; ticket: ShippedTicket }
  | { kind: "deploy"; key: string; deploy: ShippedDeploy }
  | { kind: "more"; key: string; text: string };

// The server sends fifty of each at most and counts the rest.
const more = (total: number, shown: number, noun: string): ShippedRow[] => (total > shown ? [{ kind: "more", key: `more-${noun}`, text: `${total - shown} more ${noun}` }] : []);

const shippedRows = ({ tickets, tickets_total, deploys, deploys_total }: Shipped): ShippedRow[] => [
  ...(tickets.length > 0 ? [{ kind: "head", key: "tickets", title: "Tickets", total: tickets_total, rule: false } as const] : []),
  ...tickets.map((ticket) => ({ kind: "ticket", key: ticket.id, ticket }) as const),
  ...more(tickets_total, tickets.length, "tickets"),
  ...(deploys.length > 0 ? [{ kind: "head", key: "deploys", title: "Deploys", total: deploys_total, rule: tickets.length > 0 } as const] : []),
  ...deploys.map((deploy) => ({ kind: "deploy", key: deploy.id, deploy }) as const),
  ...more(deploys_total, deploys.length, "deploys"),
];

export const ShippedFeed = ({ shipped, header }: { shipped: Shipped; header: ReactElement }) => {
  const { progressViewOffset: _, ...list } = useScreenList();
  const router = useRouter();
  const can = useAreaAccess(shipped.project_id);
  const [canTickets, canStacks] = [can?.("tickets") === true, can?.("stacks") === true];
  const rows = useMemo(() => shippedRows(shipped), [shipped]);
  const openTicket = useOpenTicket();
  const openDeploy = useCallback((id: string) => router.push(`/deploys/deploy/${id}`, { withAnchor: true }), [router]);
  const renderRow = useCallback(
    ({ item: row }: { item: ShippedRow }) => (
      <>
        {row.kind === "head" && (
          <>
            {row.rule && <View className="mb-1 mt-2 h-px bg-border" />}
            <SectionHead trailing={String(row.total)}>{row.title}</SectionHead>
          </>
        )}
        {row.kind === "ticket" && <ShippedTicketRow ticket={row.ticket} onOpen={canTickets ? openTicket : undefined} />}
        {row.kind === "deploy" && <ShippedDeployRow deploy={row.deploy} onOpen={canStacks ? openDeploy : undefined} />}
        {row.kind === "more" && <Text className="px-5 py-2 text-row text-muted-foreground">{row.text}</Text>}
      </>
    ),
    [canTickets, canStacks, openTicket, openDeploy],
  );
  return (
    <LegendList
      {...list}
      className="flex-1"
      data={rows}
      keyExtractor={(row) => row.key}
      getItemType={(row) => row.kind}
      renderItem={renderRow}
      estimatedItemSize={56}
      ListHeaderComponent={header}
    />
  );
};
