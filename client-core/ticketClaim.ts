// A lease a person or their agent holds on a ticket (ADR 0260); the server drops until once it lapses, and says so live.
export interface TicketClaim {
  by: string;
  until?: string;
}

const pad = (n: number) => String(n).padStart(2, "0");

// Hours and minutes by hand: the phone's engine formats locale times unevenly, and both clients must read the same.
const clock = (iso: string): string => {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso;
  return `${pad(date.getHours())}:${pad(date.getMinutes())}`;
};

// Names who holds the ticket and until when, or that their claim lapsed unrenewed.
export const claimTitle = (claim: TicketClaim): string =>
  claim.until ? `Claimed by ${claim.by} until ${clock(claim.until)}` : `${claim.by}'s claim lapsed`;

// The short form a property row shows beside its "Claimed" label.
export const claimValue = (claim: TicketClaim): string =>
  claim.until ? `${claim.by} · until ${clock(claim.until)}` : `${claim.by} · lapsed`;
