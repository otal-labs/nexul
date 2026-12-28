import { expect, it } from "vitest";

import { formatBytes } from "./fileSize";

it.each([
  [812, "812 B"],
  [300 * 1024, "300 KB"],
  [4.2 * 1024 ** 2, "4.2 MB"],
  [2.3 * 1024 ** 3, "2.3 GB"],
  [1024 ** 2 - 1, "1.0 MB"],
  [1024 ** 3 - 1, "1.0 GB"],
  [3 * 1024 ** 4, "3.0 TB"],
])("shortens %d bytes to %s on the web and the phone", (size, text) => {
  expect(formatBytes(size)).toBe(text);
});
