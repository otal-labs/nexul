import type { KeyboardEvent } from "react";
import { expect, it } from "vitest";

import { isSendShortcut } from "@/lib/composing";

it.each([
  ["Ctrl+Enter", { ctrlKey: true }, true],
  ["Cmd+Enter", { metaKey: true }, true],
  ["Enter alone", {}, false],
  ["Ctrl+Enter while characters are being chosen", { ctrlKey: true, nativeEvent: { isComposing: true } }, false],
  ["the same in Safari, which has ended the composition by then", { ctrlKey: true, keyCode: 229 }, false],
])("%s", (_name, event, sends) => {
  expect(isSendShortcut({ key: "Enter", metaKey: false, ctrlKey: false, nativeEvent: {}, ...event } as KeyboardEvent)).toBe(sends);
});
