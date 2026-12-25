import { expect, it } from "vitest";

import { initials, memberName } from "./person";

it.each([
  ["Alice Moreau", "AM"],
  ["Jean-Luc Picard", "JP"],
  ["  Ana  Maria  Lopez ", "AM"],
  ["alice-smith", "A"],
  ["", ""],
])("shortens %j to %j on the web and the phone", (name, short) => {
  expect(initials(name)).toBe(short);
});

it("names a member, and says in words who has left or isn't loaded yet, never by id", () => {
  const people = [{ user_id: "u-1", login: "alice", display_name: "Alice Moreau", avatar_url: "" }];
  expect(memberName(people, "u-1")).toBe("Alice Moreau");
  expect(memberName(people, "u-2")).toBe("a former member");
  expect(memberName(undefined, "u-1")).toBe("a member");
});
