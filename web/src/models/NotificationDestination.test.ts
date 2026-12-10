import { describe, expect, it } from "vitest";

import { destinationFormSchema, destinationInputOf, destinationPatchOf, type DestinationFormData } from "@/models/NotificationDestination";

const form: DestinationFormData = { name: "#ops", kind: "slack", url: "", events: ["service_down"], project_id: "all" };

describe("notification destination form", () => {
  it("lets an edit keep the saved URL by leaving it blank, while a new one needs an https URL and an event", () => {
    expect(destinationFormSchema(true).safeParse(form).success).toBe(true);
    expect(destinationFormSchema(false).safeParse(form).success).toBe(false);
    expect(destinationFormSchema(false).safeParse({ ...form, url: "http://localhost:8080/x" }).success).toBe(false);
    expect(destinationFormSchema(false).safeParse({ ...form, url: "https://hooks.example.com/x" }).success).toBe(true);
    expect(destinationFormSchema(false).safeParse({ ...form, url: "https://hooks.example.com/x", events: [] }).success).toBe(false);
  });

  it("sends no URL for an edit left blank, and every project as an empty project_id", () => {
    expect(destinationPatchOf(form)).toEqual({ name: "#ops", events: ["service_down"], project_id: "" });
    expect(destinationPatchOf({ ...form, url: "https://hooks.example.com/y", project_id: "p-1" })).toMatchObject({ url: "https://hooks.example.com/y", project_id: "p-1" });
    expect(destinationInputOf({ ...form, url: "https://hooks.example.com/y" }).project_id).toBe("");
  });
});
