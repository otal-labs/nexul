import { describe, expect, it } from "vitest";

import { solveChallenge } from "@/utils/BookingChallengeUtility";

const zeroBitsOf = async (text: string) => {
  const digest = new Uint8Array(await crypto.subtle.digest("SHA-256", new TextEncoder().encode(text)));
  let bits = 0;
  for (const byte of digest) {
    if (byte !== 0) return bits + Math.clz32(byte) - 24;
    bits += 8;
  }
  return bits;
};

describe("solveChallenge", () => {
  it("finds a nonce whose hash starts with the zero bits asked for", async () => {
    const nonce = await solveChallenge({ token: "abc.123.sig", bits: 8 });
    expect(await zeroBitsOf(`abc.123.sig${nonce}`)).toBeGreaterThanOrEqual(8);
  });
});
