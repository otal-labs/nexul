// @vitest-environment node
import { describe, expect, it } from "vitest";

import { FILE_TRANSFER_TIMEOUT_MS, REQUEST_TIMEOUT_MS, requestTimeoutMs, timedOutMessage } from "@nexul/client-core/requestTimeout";

describe("requestTimeoutMs", () => {
  it.each([
    ["an attachment upload", "/api/attachments", FILE_TRANSFER_TIMEOUT_MS],
    ["an attachment download", "/api/attachments/a-1", FILE_TRANSFER_TIMEOUT_MS],
    ["an export zip to import", "/api/imports/uploads?project_id=p-1", FILE_TRANSFER_TIMEOUT_MS],
    ["a project export", "/api/exports/e-1/download", FILE_TRANSFER_TIMEOUT_MS],
    ["any other route", "/api/tickets/t-1", REQUEST_TIMEOUT_MS],
    ["a route that only names a file route in its query", "/api/search?q=/api/attachments", REQUEST_TIMEOUT_MS],
    ["the list of exports, which is no file", "/api/exports", REQUEST_TIMEOUT_MS],
  ])("%s", (_name, path, expected) => {
    expect(requestTimeoutMs(path)).toBe(expected);
  });
});

describe("timedOutMessage", () => {
  it("tells a read apart from a write, which may not have been saved", () => {
    expect(timedOutMessage("get")).toBe("The server didn't answer in time. Try again.");
    expect(timedOutMessage("PATCH")).toContain("may not have saved");
  });
});
