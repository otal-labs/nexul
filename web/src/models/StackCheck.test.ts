import { describe, expect, it } from "vitest";

import { checkFormValues, checkInputOf } from "@/models/StackCheck";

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
