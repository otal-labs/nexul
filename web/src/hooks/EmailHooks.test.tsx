// @vitest-environment node
import { describe, expect, it } from "vitest";

import { emailFollower, getProjectMailAddressKey } from "@/hooks/EmailHooks";
import { followFrame, isStale, seeded } from "@/test/followFrame";

describe("emailFollower", () => {
  it("refetches only the project whose mail address was rotated elsewhere", async () => {
    const client = seeded([
      [[getProjectMailAddressKey, "p-1"], { enabled: true, address: "inbox+aaaa@example.com" }],
      [[getProjectMailAddressKey, "p-2"], { enabled: true, address: "inbox+cccc@example.com" }],
    ]);

    await followFrame(emailFollower, "project.mail_address_changed", { project_id: "p-1", on: true, actor_id: "u-bob" }, client);

    expect(isStale(client, [getProjectMailAddressKey, "p-1"])).toBe(true);
    expect(isStale(client, [getProjectMailAddressKey, "p-2"])).toBe(false);
  });
});
