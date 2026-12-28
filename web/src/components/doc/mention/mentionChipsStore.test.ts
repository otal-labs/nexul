import { describe, expect, it } from "vitest";

import type { MentionChipData } from "@nexul/client-core/mention";

import { getChips, publishChips, subscribeChips } from "@/components/doc/mention/mentionChipsStore";

const chip: MentionChipData = { type: "ticket", id: "t-1", title: "Fix the bug", can_open: true };

describe("mentionChipsStore", () => {
  it("tells subscribers of a published body until they unsubscribe", () => {
    let notified = 0;
    const unsubscribe = subscribeChips(() => {
      notified++;
    });
    const close = publishChips([chip]);
    expect(notified).toBe(1);
    expect(getChips().get("ticket:t-1")).toBe(chip);

    unsubscribe();
    close();
    expect(notified).toBe(1);
  });

  it("keeps a chip until the last body naming it closes", () => {
    const resolved = [chip];
    const closeFirst = publishChips(resolved);
    const closeSecond = publishChips(resolved);

    closeFirst();
    expect(getChips().get("ticket:t-1")).toBe(chip);
    closeSecond();
    expect(getChips().size).toBe(0);
  });
});
