import { describe, expect, test } from "vitest";

import { commitOf } from "@nexul/client-core/errorGroups";

describe("commitOf", () => {
  test("a deploy with no commit falls back to its id's tail", () => {
    expect(commitOf({ id: "deploy-0123456789" })).toBe("3456789");
  });

  test("a commit is cut to seven characters", () => {
    expect(commitOf({ id: "d1", commit: "abcdef0123456789" })).toBe("abcdef0");
  });
});
