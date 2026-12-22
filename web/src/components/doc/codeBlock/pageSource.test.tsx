import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { Editor } from "@tiptap/react";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { DocBodyView } from "@/components/doc/DocBodyView";
import { lowlight } from "@/components/doc/codeBlock/lowlight";
import { RichTextEditor } from "@/components/doc/RichTextEditor";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn().mockResolvedValue({ data: { chips: [] } }), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  errorMessage: vi.fn(),
}));

const source = `<main>\n${'  <p class="lead">Release notes</p>\n'.repeat(200)}</main>`;
const body = `\`\`\`html-page\n${source}\n\`\`\`\n\n\`\`\`js\nconst total = 1;\n\`\`\``;

const show = (node: React.ReactNode) =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter>{node}</MemoryRouter>
    </QueryClientProvider>,
  );

const blocks = () => [...document.querySelectorAll(".code-block-view pre code")];
const coloured = (block: Element | undefined) => block?.querySelectorAll("[class*=hljs-]").length ?? 0;
// The colours the highlighter gives the text itself, as the page showed them before.
const expected = () => {
  const count = (nodes: ReturnType<typeof lowlight.highlight>["children"], inside = false): number =>
    nodes.reduce((sum, n) => sum + (n.type === "element" ? count(n.children, true) : Number(n.type === "text" && inside)), 0);
  return count(lowlight.highlight("html-page", source).children);
};

describe("an HTML page's source", () => {
  beforeEach(() => vi.restoreAllMocks());

  it("costs a reader nothing: it is hidden from them, so it is never coloured", async () => {
    const highlight = vi.spyOn(lowlight, "highlight");
    show(<DocBodyView body={body} />);
    await waitFor(() => expect(coloured(blocks()[1])).toBeGreaterThan(0));

    expect(coloured(blocks()[0])).toBe(0);
    expect(highlight.mock.calls.filter(([language]) => language === "html-page")).toEqual([]);
  });

  it("is coloured in the editor while it is shown, and not once it is folded again", async () => {
    const user = userEvent.setup();
    show(<RichTextEditor value={body} onChange={() => {}} />);
    await screen.findByRole("button", { name: "Show code" });
    expect(coloured(blocks()[0])).toBe(0);

    await user.click(screen.getByRole("button", { name: "Show code" }));
    expect(coloured(blocks()[0])).toBe(expected());

    await user.click(screen.getByRole("button", { name: "Show code" }));
    expect(coloured(blocks()[0])).toBe(0);
  });

  it("follows what is typed into it from the start in a new page, which opens on its source", async () => {
    show(<RichTextEditor value={"```html-page\n```"} onChange={() => {}} />);
    const root = document.querySelector<HTMLElement & { editor?: Editor }>(".ProseMirror");
    await waitFor(() => expect(root?.editor).toBeDefined());

    act(() => void root?.editor?.commands.insertContentAt(1, { type: "text", text: '<p class="lead">Hi</p>' }));
    await waitFor(() => expect(coloured(blocks()[0])).toBeGreaterThan(3));
  });
});
