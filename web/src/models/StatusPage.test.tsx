import { describe, expect, it } from "vitest";

import type { ServiceDef } from "@/models/Service";
import { StatusPageFormSchema, statusPageInput, statusPageValues } from "@/models/StatusPage";

const service = (id: string, name: string, extra: Partial<ServiceDef> = {}) => ({ id, name, project_id: "p", ...extra }) as ServiceDef;

describe("status page form", () => {
  const services = [service("s-db", "acme-db-prod"), service("s-api", "acme-api-prod"), service("s-pr", "acme-api-pr-7", { derived_from: "s-api" })];
  const view = { page: { project_id: "p", public: true, title: "Acme", stacks: [{ stack_id: "s-api", name: "API" }], updated_at: "" }, incidents: [] };

  // An unlisted service's internal name must never become what strangers read just because someone ticked it.
  it("lists each base stack, listed first under its display name, an unlisted one blank", () => {
    expect(statusPageValues(view, services).rows).toEqual([
      { stack_id: "s-api", stack: "acme-api-prod", listed: true, name: "API" },
      { stack_id: "s-db", stack: "acme-db-prod", listed: false, name: "" },
    ]);
  });

  it("refuses a ticked service with no display name, and sends only listed ones", () => {
    const values = statusPageValues(view, services);
    const db = values.rows.find((row) => row.stack_id === "s-db");
    if (!db) throw new Error("the database stack is a row");
    db.listed = true;
    expect(StatusPageFormSchema.safeParse(values).success).toBe(false);
    db.name = "Database";
    expect(statusPageInput(StatusPageFormSchema.parse(values)).stacks).toEqual([
      { stack_id: "s-api", name: "API" },
      { stack_id: "s-db", name: "Database" },
    ]);
  });
});
