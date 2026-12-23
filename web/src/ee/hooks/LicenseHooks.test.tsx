import { expect, it } from "vitest";

import { licenseFollower } from "@/ee/hooks/LicenseHooks";
import { followFrame, isStale, seeded } from "@/test/followFrame";

// Each feature's card says by its own read whether the key unlocks it, so a key pasted beside it has to reach them all.
it("reads every feature's card again when the license key changes", async () => {
  const keys = ["license", "ssoSettings", "samlSettings", "ssoPublic", "branding", "branding-look", "auditSettings"];
  const client = seeded(keys.map((key) => [[key], {}]));
  await followFrame(licenseFollower, "instance.license_changed", { licensee: "Acme", features: ["sso"], removed: false }, client);
  expect(keys.filter((key) => !isStale(client, [key]))).toEqual([]);
});
