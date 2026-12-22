// @vitest-environment node
import { expect, it } from "vitest";

import mirrored from "@nexul/client-core/testdata/mirrored.json";

import { bodySnippet } from "@/utils/BodySnippet";

it.each(mirrored.snippets)("reads a body as the server does: $name", ({ body, want }) => {
  expect(bodySnippet(body)).toBe(want);
});
