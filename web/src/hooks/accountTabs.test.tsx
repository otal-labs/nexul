import { describe, expect, it } from "vitest";

import { authFollower } from "@/hooks/AuthHooks";
import { gitHubLinkFollower } from "@/hooks/GitHubLinkHooks";
import { passkeyFollower } from "@/hooks/PasskeyHooks";
import { followFrame, isStale, seeded } from "@/test/followFrame";

const keys = [["getPasskeys"], ["getIdentities"], ["github-link"], ["repositories", ""]];

describe("a person's own sign-ins, changed in another of their tabs", () => {
  it.each([
    ["passkey.added", passkeyFollower, [true, false, false, false]],
    ["passkey.removed", passkeyFollower, [true, false, false, false]],
    ["identity.unlinked", authFollower, [false, true, false, false]],
    ["github_link.changed", gitHubLinkFollower, [false, false, true, true]],
  ])("rereads on %s only what shows it", async (topic, follower, expected) => {
    const client = seeded(keys.map((key) => [key, {}]));
    await followFrame(follower, topic, { user_id: "u-1" }, client);
    expect(keys.map((key) => isStale(client, key))).toEqual(expected);
  });
});
