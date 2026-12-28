import { describe, expect, it } from "vitest";

import { checkFormSchema, checkFormValues, checkInputOf, type StackCheck } from "@/models/StackCheck";

// The server refuses a heartbeat that names a hostname or path, and a change that names a kind or hostname.
describe("checkInputOf", () => {
  it("sends a heartbeat without the hostname the form still holds", () => {
    const form = { ...checkFormValues(["app.example.com"]), kind: "heartbeat" as const, interval_minutes: 60, grace_minutes: 5 };
    expect(checkInputOf(form, false)).toEqual({ kind: "heartbeat", interval_seconds: 3600, grace_seconds: 300 });
  });

  it("sends an edit without the kind and hostname, which never change", () => {
    const form = { ...checkFormValues(["app.example.com"]), path: "/health" };
    expect(checkInputOf(form, true)).toEqual({ name: "", path: "/health", interval_seconds: 60 });
  });
});

describe("a check an agent set to run every 100 seconds", () => {
  const check = { id: "ck-1", kind: "http", name: "Web", hostname: "app.example.com", path: "/", interval_seconds: 100, grace_seconds: 0 } as StackCheck;
  const schema = checkFormSchema(check);
  const opened = checkFormValues([], check);

  it("shows a readable interval and is renamed without changing it", () => {
    const parsed = schema.safeParse({ ...opened, name: "Shop", interval_minutes: String(opened.interval_minutes) });
    expect(parsed.success && checkInputOf(parsed.data, true)).toMatchObject({ name: "Shop", interval_seconds: 100 });
    expect(opened.interval_minutes).toBe(1.67);
  });

  it("still takes only whole minutes for a new interval", () => {
    expect(schema.safeParse({ ...opened, interval_minutes: 2.5 }).success).toBe(false);
  });
});
