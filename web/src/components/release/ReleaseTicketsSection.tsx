import { TicketIcon } from "lucide-react";

import { RELEASE_TICKET_LIMIT } from "@nexul/client-core/releases";

import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Microheader } from "@/components/Microheader";
import { AddReleaseTicketMenu } from "@/components/release/AddReleaseTicketMenu";
import { ReleaseTicketRow } from "@/components/release/ReleaseTicketRow";
import { useFetchReleaseTickets } from "@/hooks/ReleaseHooks";
import type { Release } from "@/models/Release";

interface ReleaseTicketsSectionProps {
  release: Release;
}

// The release's tickets the viewer may open; a ticket in a project they cannot read is neither shown nor counted.
export const ReleaseTicketsSection = ({ release }: ReleaseTicketsSectionProps) => {
  const { data, error, isPending } = useFetchReleaseTickets(release.id);
  return (
    <section aria-labelledby="release-tickets" className="space-y-2">
      <div className="flex items-center justify-between">
        <Microheader id="release-tickets">
          Tickets{data && <span className="ml-2 tabular-nums">{data.total}</span>}
        </Microheader>
        {!release.archived && <AddReleaseTicketMenu release={release} />}
      </div>
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} title="Couldn't load this release's tickets." />}
      {data && data.items.length === 0 && (
        <EmptyState icon={TicketIcon} title="No tickets yet" message="Add tickets here, or from a ticket's Release row." size="compact" className="border-0" />
      )}
      {data && data.items.length > 0 && (
        <ul className="divide-y divide-border border-y border-border">
          {data.items.map((entry) => (
            <ReleaseTicketRow key={entry.id} entry={entry} releaseProjectId={release.project_id} />
          ))}
        </ul>
      )}
      {data && data.total > RELEASE_TICKET_LIMIT && (
        <p className="text-xs text-muted-foreground">
          Showing the first {RELEASE_TICKET_LIMIT} of {data.total} tickets.
        </p>
      )}
    </section>
  );
};
