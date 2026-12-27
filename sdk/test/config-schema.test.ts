import { describe, expect, it } from "bun:test";
import { defaultConfigValues, inputValues, toJsonSchema, type ConfigSchema } from "../src/config-schema.ts";

const schema = {
  channel: { type: "string", label: "Chat channel", enum: ["general", "eng"] },
  threshold: { type: "number", default: 5 },
  enabled: { type: "boolean" },
} satisfies ConfigSchema;

describe("defaultConfigValues", () => {
  it("uses the declared default when present", () => {
    expect(defaultConfigValues(schema).threshold).toBe(5);
  });

  it("falls back to the type's zero value otherwise", () => {
    const values = defaultConfigValues(schema);
    expect(values.channel).toBe("");
    expect(values.enabled).toBe(false);
  });
});

describe("toJsonSchema", () => {
  it("renders each field as a JSON Schema property, carrying label/default/enum through", () => {
    const jsonSchema = toJsonSchema(schema) as { properties: Record<string, unknown> };
    expect(jsonSchema.properties.channel).toEqual({ type: "string", title: "Chat channel", enum: ["general", "eng"] });
    expect(jsonSchema.properties.threshold).toEqual({ type: "number", default: 5 });
    expect(jsonSchema.properties.enabled).toEqual({ type: "boolean" });
  });

  it("renders a semantic picker as a string with its format", () => {
    const jsonSchema = toJsonSchema({ projectId: { type: "project", label: "Project", required: true } }) as {
      properties: Record<string, unknown>;
      required: string[];
    };
    expect(jsonSchema.properties.projectId).toEqual({ type: "string", format: "project", title: "Project" });
    expect(jsonSchema.required).toEqual(["projectId"]);
  });
});

describe("inputValues", () => {
  const inputs = {
    pr: { type: "string", required: true },
    depth: { type: "number", default: 2 },
    notify: { type: "boolean" },
    level: { type: "string", enum: ["low", "high"] },
  } satisfies ConfigSchema;

  it("types what was typed, fills in defaults and leaves out what nobody gave", () => {
    expect(inputValues(inputs, { pr: " https://example.com/1 ", notify: "true" })).toEqual({ pr: "https://example.com/1", depth: 2, notify: true } as never);
  });

  it.each([
    [{}, "pr is required"],
    [{ pr: "x", depth: "deep" }, "depth takes a number"],
    [{ pr: "x", notify: "yes" }, "notify takes true or false"],
    [{ pr: "x", level: "mid" }, "level takes one of low, high"],
  ])("refuses %p, naming the field", (typed, message) => {
    expect(() => inputValues(inputs, typed as Record<string, string>)).toThrow(message);
  });
});
