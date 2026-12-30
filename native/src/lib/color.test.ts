import { avatarFill } from "@/lib/color";

describe("avatarFill", () => {
  it("is one flat colour, and another person's is different", () => {
    expect(avatarFill("bob_nw")).toMatch(/^rgb\(\d+, \d+, \d+\)$/);
    expect(avatarFill("bob_a")).not.toBe(avatarFill("bob_b"));
  });
});
