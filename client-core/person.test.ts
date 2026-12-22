import { expect, it } from "vitest";

import { initials } from "./person";

it.each([
  ["Alice Moreau", "AM"],
  ["Jean-Luc Picard", "JP"],
  ["  Ana  Maria  Lopez ", "AM"],
  ["alice-smith", "A"],
  ["", ""],
])("shortens %j to %j on the web and the phone", (name, short) => {
  expect(initials(name)).toBe(short);
});
