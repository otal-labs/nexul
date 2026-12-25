import { afterEach, describe, expect, it, vi } from "vitest";
import * as Y from "yjs";

import { CollabRichTextEditor } from "@/components/doc/collab/CollabRichTextEditor";
import type { CollabSession } from "@/components/doc/collab/useCollabSession";
import { testClient, renderWithClient } from "@/test/renderWithClient";

vi.mock("@/components/doc/RichTextEditor", () => ({ RichTextEditor: () => <p>editor</p> }));
vi.mock("@/components/doc/DocBodyView", () => ({ DocBodyView: () => <p>static body</p> }));

afterEach(() => vi.restoreAllMocks());

const session = (key: number, synced: boolean) => ({ key, synced, connected: true, doc: new Y.Doc(), provider: {}, user: {}, seed: false, applyError: false }) as unknown as CollabSession;

describe("CollabRichTextEditor", () => {
  // jsdom has no layout, so the held height stands in for the scroll position a collapse to nothing would lose.
  it("holds the text's height while someone else's save swaps the editor for a fresh one", () => {
    vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockReturnValue(4200);
    const { container, rerender } = renderWithClient(<CollabRichTextEditor session={session(0, true)} value="Long" onChange={vi.fn()} />, testClient());
    const frame = container.firstElementChild as HTMLElement;
    expect(frame.style.minHeight).toBe("");
    rerender(<CollabRichTextEditor session={session(1, false)} value="Longer" onChange={vi.fn()} />);
    expect(frame.style.minHeight).toBe("4200px");
    expect(frame).toHaveTextContent("static body");
  });
});
