import type { BookingChallenge } from "@/models/Booking";

const zeroBits = (bytes: Uint8Array): number => {
  let bits = 0;
  for (const byte of bytes) {
    if (byte !== 0) return bits + Math.clz32(byte) - 24;
    bits += 8;
  }
  return bits;
};

// Finds the nonce the server's booking challenge asks for: SHA-256 of token and nonce starting with bits zero bits.
export const solveChallenge = async ({ token, bits }: BookingChallenge): Promise<string> => {
  const encoder = new TextEncoder();
  for (let nonce = 0; ; nonce++) {
    const digest = new Uint8Array(await crypto.subtle.digest("SHA-256", encoder.encode(token + nonce)));
    if (zeroBits(digest) >= bits) return String(nonce);
  }
};
