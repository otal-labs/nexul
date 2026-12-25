import { describe, expect, it } from "vitest";

import { holdOutsideImages, holdsImage, reportedByMember } from "@nexul/client-core/ticketText";

describe("reportedByMember", () => {
  it.each([
    ["user", true],
    ["user:mcp", true],
    ["form", false],
    ["email", false],
    ["public", false],
    ["import", false],
    ["github", false],
  ])("a reporter of kind %s is a member: %s", (kind, member) => {
    expect(reportedByMember({ kind })).toBe(member);
  });

  it("holds a ticket with no reporter, as one from outside", () => {
    expect(reportedByMember(undefined)).toBe(false);
  });
});

describe("holdOutsideImages", () => {
  it("turns an image from another site into a link the reader follows, so nothing loads it", () => {
    expect(holdOutsideImages("Before ![pixel](http://203.0.113.9/p.png) after")).toBe(
      "Before [Show image from 203.0.113.9](http://203.0.113.9/p.png) after",
    );
    expect(holdOutsideImages('![x](<https://example.com/a b.png> "title")')).toBe(
      '[Show image from example.com](<https://example.com/a b.png> "title")',
    );
  });

  it("fails closed on image syntax it does not split, such as a reference image", () => {
    expect(holdOutsideImages("![logo][1]\n\n[1]: https://example.com/logo.png")).toBe(
      "\\![logo][1]\n\n[1]: https://example.com/logo.png",
    );
    expect(holdOutsideImages("![a](https://example.com/x_(1).png)")).not.toMatch(/(?<!\\)!\[/);
  });

  it("leaves an escaped exclamation mark before a link alone, which would make it an image", () => {
    for (const text of ["Look\\![`a\\]b`](https://example.com/x.png)", "\\![a[b]](https://example.com/x.png)", "Look\\![here](https://example.com/x)"]) {
      expect(holdOutsideImages(text)).toBe(text);
    }
    expect(holdOutsideImages("\\\\![a](https://example.com/x.png)")).toBe("\\\\[Show image from example.com](https://example.com/x.png)");
  });

  it("keeps the instance's own attachments as images", () => {
    const own = "![shot](/api/attachments/01a2-b3)";
    expect(holdOutsideImages(own)).toBe(own);
    expect(holdsImage("/api/attachments/01a2-b3")).toBe(false);
  });

  it("leaves an image a backtick fence quotes as the sender wrote it, and holds one in a ~~~ block or an unclosed fence", () => {
    const quoted = "Mail:\n\n````text\n![pixel](https://example.com/p.png)\n````\nafter ![b](https://example.com/b.png)";
    expect(holdOutsideImages(quoted)).toBe(
      "Mail:\n\n````text\n![pixel](https://example.com/p.png)\n````\nafter [Show image from example.com](https://example.com/b.png)",
    );
    expect(holdOutsideImages("~~~\n![p](https://example.com/p.png)\n~~~")).toBe("~~~\n[Show image from example.com](https://example.com/p.png)\n~~~");
    expect(holdOutsideImages("```\n![p](https://example.com/p.png)")).toBe("```\n[Show image from example.com](https://example.com/p.png)");
  });

  it("holds every image when holding moves a fence, so a kept code block can't turn back into markdown", () => {
    const body = "- a\n   ~~~ ![q~](https://example.com/h0.png)\n```js `x`\n![p](https://example.com/p.png)\n````\n~~~";
    expect(holdOutsideImages(body)).not.toMatch(/(?<!\\)!\[p\]/);
  });
});
