import { describe, expect, it } from "vitest";

// vite.config.ts copies every one of these folders into the build except Liberation.
const family = (file: string) => file.split("/").at(-2)!;
const shipped = [...new Set(Object.keys(import.meta.glob("/node_modules/@excalidraw/excalidraw/dist/prod/fonts/*/*.woff2")).map(family))].filter(
  (f) => f !== "Liberation",
);
const licensed = new Set(Object.keys(import.meta.glob("/public/excalidraw/fonts/*/LICENSE.txt")).map(family));

describe("the whiteboard's fonts", () => {
  it("are found", () => {
    expect(shipped.length).toBeGreaterThan(0);
  });

  it.each(shipped)("%s ships with its licence", (name) => {
    expect(licensed.has(name)).toBe(true);
  });
});
