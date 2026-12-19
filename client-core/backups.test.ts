import { describe, expect, it } from "vitest";

import { backupConfigured, backupHeadline } from "@nexul/client-core/backups";

const saved = { endpoint: "https://s3.example.com", bucket: "acme", access_key_id: "AKIA", secret_access_key_set: true };

describe("backupConfigured", () => {
  it("needs every field and a stored secret", () => {
    expect(backupConfigured(saved)).toBe(true);
    expect(backupConfigured({ ...saved, secret_access_key_set: false })).toBe(false);
    expect(backupConfigured({ ...saved, bucket: "" })).toBe(false);
  });
});

describe("backupHeadline", () => {
  it("reads a failed newest backup as failed even while the schedule is on", () => {
    expect(backupHeadline(true, { status: "failed" })).toBe("failed");
    expect(backupHeadline(false, { status: "failed" })).toBe("failed");
  });

  it("reads the schedule otherwise, with or without a backup", () => {
    expect(backupHeadline(true, { status: "completed" })).toBe("on");
    expect(backupHeadline(true, undefined)).toBe("on");
    expect(backupHeadline(false, { status: "running" })).toBe("off");
  });
});
