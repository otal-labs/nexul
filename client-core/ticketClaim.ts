// A lease a person or their agent holds on a ticket (ADR 0260); the server drops until once it lapses, and says so live.
export interface TicketClaim {
  by: string;
  until?: string;
}

// The web's clock: the viewer's locale and its digits, on a 24-hour cycle; an unreadable time shows as sent.
const clock = (iso: string): string => {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso;
  return date.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", hourCycle: "h23" });
};

// Names who holds the ticket and until when, or that their claim lapsed unrenewed.
export const claimTitle = (claim: TicketClaim): string =>
  claim.until ? `Claimed by ${claim.by} until ${clock(claim.until)}` : `${claim.by}'s claim lapsed`;

// The short form a property row shows beside its "Claimed" label.
export const claimValue = (claim: TicketClaim): string =>
  claim.until ? `${claim.by} · until ${clock(claim.until)}` : `${claim.by} · lapsed`;
