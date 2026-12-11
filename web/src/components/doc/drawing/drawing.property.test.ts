import { describe, expect, it } from "vitest";

import { readScene } from "@/components/doc/drawing/drawing";

const mulberry32 = (seed: number) => () => {
  seed = (seed + 0x6d2b79f5) | 0;
  let t = Math.imul(seed ^ (seed >>> 15), 1 | seed);
  t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
  return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
};

// Parts of a scene file anyone with the attachment could have written, valid and hostile alike.
const elementParts = [
  { type: "rectangle" }, { type: "iframe", link: "https://example.com" }, { type: "embeddable" }, { type: "text", link: "javascript:alert(1)" },
  { type: "image", fileId: "f1", link: null }, { type: 7 }, null, "rectangle", [], { link: "https://example.com" },
];
const fileParts = [
  { dataURL: "data:image/png;base64,AAAA" }, { dataURL: "DATA:IMAGE/SVG+XML,<svg onload=alert(1)>" }, { dataURL: "  data:image/svg+xml;base64,PHN2Zz4=" },
  { dataURL: "https://example.com/a.png" }, { dataURL: 5 }, null, { dataURL: " data:image/jpeg;base64,/9j/" }, {},
];
const backgrounds = ["#fff", 3, null, "url(javascript:alert(1))", undefined];

describe("readScene", () => {
  it("keeps no frame, embed, link or non-raster file, and reading its own output again changes nothing", () => {
    const next = mulberry32(1210);
    const pick = <T,>(xs: T[]) => xs[Math.floor(next() * xs.length)]!;
    for (let i = 0; i < 2000; i++) {
      const files = Object.fromEntries(Array.from({ length: Math.floor(next() * 4) }, (_, k) => [`f${k}`, pick(fileParts)]));
      const raw = { elements: Array.from({ length: Math.floor(next() * 6) }, () => pick(elementParts)), files, appState: { viewBackgroundColor: pick(backgrounds) } };
      const scene = readScene(JSON.stringify(next() < 0.1 ? pick([raw.elements, raw.files, null, 1]) : raw));
      if (scene === null || scene === "too-large") continue;

      for (const element of scene.elements) {
        expect(["iframe", "embeddable"]).not.toContain(element.type);
        if ("link" in element) expect(element.link).toBeNull();
      }
      for (const file of Object.values(scene.files)) expect(String(file.dataURL).trimStart().toLowerCase()).toMatch(/^data:image\/(?!svg)/);
      expect(readScene(JSON.stringify(scene))).toEqual(scene);
    }
  });
});
