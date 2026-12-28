// @vitest-environment node
import { expect, it } from "vitest";

import mirrored from "@nexul/client-core/testdata/mirrored.json";

import { RESERVED_SLUGS, slugify as workspaceSlug } from "@/models/Workspace";
import router from "@/Router.tsx?raw";
import { slugify } from "@/utils/SlugUtility";

it.each(mirrored.slugs)("names a stack's slug as the server does: $text", ({ text, want }) => {
  expect(slugify(text)).toBe(want);
});

it.each(mirrored.workspaceSlugs)("names a workspace's address as the server does: $text", ({ text, want }) => {
  expect(workspaceSlug(text)).toBe(want);
});

// Such a page would open in place of the workspace's own under the same address, as /book/board opened a booking page.
it("keeps for itself every address the app has pages below", () => {
  const own = [...router.matchAll(/path: "\/([a-z]+)\//g)].map((match) => match[1] ?? "");
  expect(own).toContain("book");
  expect(own.filter((segment) => !RESERVED_SLUGS.has(segment))).toEqual([]);
});

it("refuses the addresses the server keeps for itself", () => {
  expect([...RESERVED_SLUGS].sort()).toEqual(mirrored.reservedSlugs);
});

it("keeps every top-level page's address from being a workspace's, whose own pages it would hide", () => {
  const pages = [...router.matchAll(/path: "\/([a-z]+)/g)].map((match) => match[1]!);
  expect(pages.length).toBeGreaterThan(5);
  expect(pages.filter((page) => !RESERVED_SLUGS.has(page))).toEqual([]);
});
