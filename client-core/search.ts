// Mirrors internal/mentions/find.go: what GET /api/search returns.
export type SearchKind = "ticket" | "doc" | "pull_request" | "stack" | "automation" | "channel" | "memory" | "meeting" | "release";

// One hit of the workspace search; in_body marks a ticket, doc or meeting found only through its text or call notes.
export interface SearchHit {
  type: SearchKind;
  id: string;
  title: string;
  hint?: string;
  status_label?: string;
  // The board stage of a ticket hit's status: backlog, progress, review, testing or done.
  status_kind?: string;
  project_id?: string;
  // The ticket a pull request opens.
  ticket_id?: string;
  in_body: boolean;
  // A ticket or doc that holds none of the words and is only close to them in meaning; in_body is true beside it.
  by_meaning?: boolean;
  updated_at: string;
}

export interface SearchFound {
  hits: SearchHit[];
  // Kinds that had more hits than the limit.
  more: SearchKind[];
  // The words answered alone; asking again with meaning=wait may add what is close in meaning.
  meaning_later?: boolean;
}

export interface SearchGroup {
  heading: string;
  hits: SearchHit[];
}

// The server's kind order.
export const searchKinds: { kind: SearchKind; heading: string }[] = [
  { kind: "ticket", heading: "Tickets" },
  { kind: "doc", heading: "Docs" },
  { kind: "pull_request", heading: "Pull requests" },
  { kind: "stack", heading: "Stacks" },
  { kind: "automation", heading: "Automations" },
  { kind: "channel", heading: "Channels" },
  { kind: "memory", heading: "Memories" },
  { kind: "meeting", heading: "Meetings" },
  { kind: "release", heading: "Releases" },
];

export const IN_TEXT = "In text";
export const CLOSE_IN_MEANING = "Close in meaning";

// A group per kind of title hits, then the tickets and docs found only in their text under In text, then those close in
// meaning; only the kinds shown count, so an app that cannot open a kind leaves it out. Empty groups are dropped.
export const groupSearchHits = (hits: SearchHit[], shown: SearchKind[] = searchKinds.map((k) => k.kind)): SearchGroup[] => {
  const kept = hits.filter((hit) => shown.includes(hit.type));
  const titled = searchKinds.map(({ kind, heading }) => ({ heading, hits: kept.filter((hit) => hit.type === kind && !hit.in_body) }));
  const body = kept.filter((hit) => hit.in_body);
  return [
    ...titled,
    { heading: IN_TEXT, hits: body.filter((hit) => !hit.by_meaning) },
    { heading: CLOSE_IN_MEANING, hits: body.filter((hit) => hit.by_meaning) },
  ].filter((group) => group.hits.length > 0);
};

// Whether a shown kind had more hits than the answer holds, so the app can suggest another word.
export const searchCut = (found: SearchFound | undefined, shown: SearchKind[] = searchKinds.map((k) => k.kind)): boolean =>
  !!found && found.hits.length > 0 && found.more.some((kind) => shown.includes(kind));
