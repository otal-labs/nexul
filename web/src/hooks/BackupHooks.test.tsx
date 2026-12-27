// @vitest-environment node
import { describe, expect, it } from "vitest";

import { backupFollower, getBackupSettingsKey, getBackupsKey } from "@/hooks/BackupHooks";
import { followFrame, isStale, seeded } from "@/test/followFrame";

const seed = () =>
  seeded([
    [[getBackupsKey], { items: [], total: 0, has_more: false }],
    [[getBackupSettingsKey], { enabled: true }],
  ]);

describe("backupFollower", () => {
  it.each(["instance.backup_started", "instance.backup_completed", "instance.backup_failed"])("rereads the list, and only the list, on %s", async (topic) => {
    const client = seed();

    await followFrame(backupFollower, topic, { id: "b1", name: "nexul-v1.0.0-20260301T020000.db" }, client);

    expect(isStale(client, [getBackupsKey])).toBe(true);
    expect(isStale(client, [getBackupSettingsKey])).toBe(false);
  });

  it.each(["instance.restore_changed", "instance.backup_proposal_changed"])("rereads the settings, where a restore and a proposal live, on %s", async (topic) => {
    const client = seed();

    await followFrame(backupFollower, topic, { state: "failed" }, client);

    expect(isStale(client, [getBackupSettingsKey])).toBe(true);
    expect(isStale(client, [getBackupsKey])).toBe(false);
  });
});
