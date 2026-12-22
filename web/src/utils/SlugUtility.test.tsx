// @vitest-environment node
import { expect, it } from "vitest";

import mirrored from "@nexul/client-core/testdata/mirrored.json";

import { RESERVED_SLUGS, slugify as workspaceSlug } from "@/models/Workspace";
import { slugify } from "@/utils/SlugUtility";

it.each(mirrored.slugs)("names a stack's slug as the server does: $text", ({ text, want }) => {
  expect(slugify(text)).toBe(want);
});

it.each(mirrored.workspaceSlugs)("names a workspace's address as the server does: $text", ({ text, want }) => {
  expect(workspaceSlug(text)).toBe(want);
});

it("refuses the addresses the server keeps for itself", () => {
  expect([...RESERVED_SLUGS].sort()).toEqual(mirrored.reservedSlugs);
});
