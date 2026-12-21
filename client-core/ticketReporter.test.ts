import { describe, expect, it } from "vitest";

import { reporterLabel } from "@nexul/client-core/ticketReporter";

describe("reporterLabel", () => {
  it("never names a member for a ticket that came from outside", () => {
    expect(reporterLabel({ kind: "email", source: "alice@example.com" })).toBe("Nexul · email from alice@example.com, unverified");
    expect(reporterLabel({ kind: "email" })).toBe("Nexul · email from an unknown sender, unverified");
    expect(reporterLabel({ kind: "form" })).toBe("Form · no email given");
    expect(reporterLabel({ kind: "github", login: "alice" })).toBe("alice on GitHub");
    expect(reporterLabel({ kind: "import", source: "github" })).toBe("Nexul · imported from github");
  });

  it("names the member it was filed by or for", () => {
    const nameOf = (login: string) => `${login} (named)`;
    expect(reporterLabel({ kind: "user", login: "alice" }, nameOf)).toBe("alice (named)");
    expect(reporterLabel({ kind: "user:mcp", login: "alice" }, nameOf)).toBe("Nexul · from alice (named)");
    expect(reporterLabel({ kind: "user:mcp" })).toBe("Nexul");
    expect(reporterLabel({ kind: "automation", automation_name: "Triage" })).toBe("Nexul · Triage");
  });
});
