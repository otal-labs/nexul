// @vitest-environment node
import { describe, expect, it } from "vitest";

import { serverFailureMessage, withoutIds } from "@nexul/client-core/serverFailure";

describe("serverFailureMessage", () => {
  it.each([
    ["a 500 hides its message and gives the reference", 500, { message: "internal error", code: "INTERNAL", request_id: "r-1" }, "Something went wrong on the server, so this didn't happen. Try again. If it keeps happening, give your admin this reference: r-1"],
    ["a 503 keeps the server's own words", 503, { message: "Cloudflare is not connected — connect it in Settings → Connectors", code: "RETRYABLE", request_id: "r-2" }, "Cloudflare is not connected — connect it in Settings → Connectors. If it keeps happening, give your admin this reference: r-2"],
    ["a proxy's 502 page reads as plain words", 502, "<html><body><h1>502 Bad Gateway</h1></body></html>", "The server can't be reached right now. Try again in a moment."],
    ["a proxy's 413 page says what to change", 413, "<html><body>413 Request Entity Too Large</body></html>", "That's too large to send. Try a smaller file or less text."],
    ["the server's own 413 keeps its words", 413, { message: "the request body is too large", code: "TOO_LARGE" }, "the request body is too large"],
  ])("%s", (_name, status, body, want) => {
    expect(serverFailureMessage(status, body)).toBe(want);
  });

  it.each([[undefined], [400], [404]])("leaves a %s to the caller", (status) => {
    expect(serverFailureMessage(status, { message: "invalid", code: "INVALID" })).toBeUndefined();
  });
});

describe("withoutIds", () => {
  const id = "01a2a0ed-8342-7cb0-9a41-c96a05e42bc4";
  it.each([
    [`ticket ${id} is done and is never reopened; report a bug found in it instead`, "ticket is done and is never reopened; report a bug found in it instead"],
    [`update doc ${id}: change request ${id} is no longer open: conflict`, "update doc: change request is no longer open: conflict"],
    [`no stack "${id}" here (${id})`, "no stack here"],
    ["ACM-12 already waits on 2026-12-23", "ACM-12 already waits on 2026-12-23"],
  ])("%s", (message, want) => {
    expect(withoutIds(message)).toBe(want);
  });
});
