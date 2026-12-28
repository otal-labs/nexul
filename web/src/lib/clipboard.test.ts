import { toast } from "sonner";
import { afterEach, expect, it, vi } from "vitest";

import { copyText } from "@/lib/clipboard";

vi.mock("sonner", () => ({ toast: { error: vi.fn() } }));

afterEach(() => vi.unstubAllGlobals());

it.each([
  ["refuses it", { writeText: () => Promise.reject(new Error("denied")) }],
  ["offers no clipboard, as over plain http", undefined],
])("says the text was not copied when the browser %s", async (_, clipboard) => {
  vi.stubGlobal("navigator", { clipboard });
  expect(await copyText("log")).toBe(false);
  expect(toast.error).toHaveBeenCalledWith("The browser refused the clipboard");
});
