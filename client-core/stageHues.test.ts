import ts from "typescript";
import { expect, it } from "vitest";

// Each app writes its stages' hues itself, the web as a dot's class and the phone as a glyph's ink; vitest runs from web/.
const hues = (file: string, row: RegExp) => Object.fromEntries([...(ts.sys.readFile(`../${file}`) ?? "").matchAll(row)].map(([, kind, hue]) => [kind, hue]));

it("draws a board stage in the same hue on the phone as on the web", () => {
  const web = hues("web/src/models/Status.tsx", /kind: StatusKind\.(\w+), label: "[^"]+".* dot: "bg-([^"]+)"/g);
  expect(Object.keys(web)).toHaveLength(5);
  expect(hues("native/src/components/StatusGlyph.tsx", /\[StatusKind\.(\w+)\]: \{ icon: \w+, ink: "--color-([^"]+)" \}/g)).toEqual(web);
});
