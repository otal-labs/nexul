import ts from "typescript";
import { expect, it } from "vitest";

// Each app writes its stage table itself, since its own Tailwind reads the class names there; vitest runs from web/.
const stages = (app: string) =>
  [...(ts.sys.readFile(`../${app}/src/models/Status.tsx`) ?? "").matchAll(/kind: StatusKind\.(\w+), label: "([^"]+)".* dot: "([^"]+)"/g)].map(([, kind, label, dot]) => ({ kind, label, dot }));

it("draws a board stage in the same order, name and hue on the phone as on the web", () => {
  expect(stages("web")).toHaveLength(5);
  expect(stages("native")).toEqual(stages("web"));
});
