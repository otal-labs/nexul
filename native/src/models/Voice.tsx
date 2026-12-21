// Matches internal/voice's occupancy JSON: one call's people, keyed by the conversation its room is named after.
export interface VoiceOccupant {
  identity: string;
  name: string;
}

export type VoiceOccupancy = Record<string, VoiceOccupant[]>;
