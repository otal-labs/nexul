import { expect, it } from "vitest";

import { findPerson, initials, memberName, personLabel } from "./person";

it.each([
  ["Alice Moreau", "AM"],
  ["Jean-Luc Picard", "JP"],
  ["  Ana  Maria  Lopez ", "AM"],
  ["alice-smith", "A"],
  ["😀 Bob", "😀B"],
  ["🇳🇴 Bob", "🇳🇴B"],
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

it("names whoever wrote something by the login it holds, and in words once only their account's id is left", () => {
  const people = [{ user_id: "u-1", login: "alice", display_name: "Alice Moreau", avatar_url: "" }];
  const id = "01a2ab15-36eb-7417-ac56-8e1742d48510";
  expect(personLabel(findPerson(people, "alice"))).toBe("Alice Moreau");
  expect(personLabel(findPerson(people, "oscar"))).toBe("oscar");
  expect(personLabel(findPerson(people, id))).toBe("a former member");
  expect(personLabel(findPerson(undefined, id))).toBe("a member");
  expect(findPerson(people, id)).toBe(findPerson(people, id));
});
