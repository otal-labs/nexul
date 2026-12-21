import ts from "typescript";
import { describe, expect, it } from "vitest";

import { NotificationKind, SubjectType } from "@nexul/client-core/notifications";

// Read from disk like routePermissions.test.ts; vitest runs from web/.
const model = ts.sys.readFile(ts.sys.resolvePath(`${ts.sys.getCurrentDirectory()}/../internal/workspace/model.go`)) ?? "";
const goValues = (type: string) => [...model.matchAll(new RegExp(`^\\s*\\w+\\s+${type}\\s*=\\s*"([^"]+)"`, "gm"))].map((m) => m[1]);

// Both apps type their label and icon tables over these, so a server value missing here is one neither app can show.
describe("the notification values both apps know", () => {
  it.each([
    ["Kind", NotificationKind],
    ["SubjectType", SubjectType],
  ])("match the server's %s", (type, values) => {
    const server = goValues(type);
    expect(server.length).toBeGreaterThan(10);
    expect(new Set(Object.values(values))).toEqual(new Set(server));
  });
});
