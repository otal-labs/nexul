import { describe, expect, it } from "vitest";

import { exportContents } from "@nexul/client-core/exports";

describe("exportContents", () => {
  it("names one of a kind in the singular and the rest in the plural", () => {
    expect(exportContents({ tickets: 1, comments: 0, docs: 2, files: 1200 })).toBe("1 ticket, 0 comments, 2 docs, 1,200 files");
  });
});
