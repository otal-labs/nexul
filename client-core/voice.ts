// Matches internal/voice's occupancy JSON: one call's people, keyed by the conversation its room is named after.
export interface VoiceOccupant {
  identity: string;
  name: string;
}

export type VoiceOccupancy = Record<string, VoiceOccupant[]>;

// "Lena, Sam and Bob" from display names; past three, "Lena, Sam and 6 others".
export const roomNames = (names: string[]): string => {
  const first = names.map((name) => name.trim().split(/\s+/)[0] || name);
  if (first.length <= 1) return first.join("");
  if (first.length <= 3) return `${first.slice(0, -1).join(", ")} and ${first.at(-1)}`;
  return `${first.slice(0, 2).join(", ")} and ${first.length - 2} others`;
};
