// A list someone is editing: what it held when they last touched it, and what they made of it.
export interface HeldList<T extends string = string> {
  from: T[];
  to: T[];
}

// The edited list over what the server holds now: only what its editor added or took off differs, so what a colleague
// saved meanwhile is neither undone nor shown as the editor's own change.
export const withHeld = <T extends string>(held: HeldList<T> | undefined, now: T[]): T[] => {
  if (!held) return now;
  const mine = held.to.filter((item) => now.includes(item) || !held.from.includes(item));
  return [...mine, ...now.filter((item) => !held.from.includes(item) && !held.to.includes(item))];
};
