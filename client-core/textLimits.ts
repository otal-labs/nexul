// The server's length limits (ADR 0604): a name or a title in characters, a body in bytes as it is stored.
export const nameMax = 500;
export const textMax = 2_000_000;

// A copy's name: the original's with a suffix such as " (copy)", shortened where the two would not fit.
export const nameWith = (name: string, suffix: string): string =>
  name.length + suffix.length > nameMax ? `${name.slice(0, nameMax - suffix.length - 1)}…${suffix}` : name + suffix;

export const textBytes = (text: string): number => new TextEncoder().encode(text).length;

export type TextRoom = "fits" | "near" | "over";

export const textRoom = (bytes: number): TextRoom => {
  if (bytes > textMax) return "over";
  if (bytes > textMax * 0.9) return "near";
  return "fits";
};
