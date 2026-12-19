import { describe, expect, it } from "vitest";

import { releaseTicketKey } from "@nexul/client-core/releases";

describe("releaseTicketKey", () => {
  it("names a ticket by its own project's prefix, which may not be the release's project", () => {
    const projects = [
      { id: "p-1", prefix: "WEB" },
      { id: "p-2", prefix: "API" },
    ];
    expect(releaseTicketKey({ project_id: "p-2", number: 7 }, projects)).toBe("API-7");
    expect(releaseTicketKey({ project_id: "p-3", number: 7 }, projects)).toBe("");
    expect(releaseTicketKey({ project_id: "p-1", number: 7 }, undefined)).toBe("");
  });
});

