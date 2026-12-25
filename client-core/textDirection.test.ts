// @vitest-environment node
import { describe, expect, it } from "vitest";

import { textDirection } from "@nexul/client-core/textDirection";

describe("a text's direction", () => {
  it.each([
    ["مرحبا world", "rtl"],
    ["1. \"שלום\" world", "rtl"],
    ["(hello) مرحبا", "ltr"],
    ["你好 مرحبا", "ltr"],
    ["𞤀𞤣𞤤𞤢𞤥", "rtl"],
    ["٣٠ + 12 ، 🎉", undefined],
    ["", undefined],
  ])("%s is %s, by its first letter", (text, direction) => {
    expect(textDirection(text)).toBe(direction);
  });
});
