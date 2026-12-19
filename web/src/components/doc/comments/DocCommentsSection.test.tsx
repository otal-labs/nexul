import { render } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { DocCommentsSection } from "@/components/doc/comments/DocCommentsSection";
import { docBareText } from "@nexul/client-core/docComments";
import type { Message } from "@/models/Chat";
import type { Doc } from "@/models/Doc";

const note = (id: string, more: Partial<Message> = {}): Message => ({
  id, conversation_id: "c-1", author_id: "u-1", author_kind: "user", body: "fix", mentions: null, created_at: "", updated_at: "", anchor: id, ...more,
});
const comments = ["one", "two", "three"].map((id) => note(id));

let listed = comments;
vi.mock("@/hooks/DocCommentHooks", () => ({
  useFetchDocComments: () => ({ data: { conversation_id: "c-1", comments: listed }, error: null }),
  usePostDocComment: () => ({ isPending: false, mutateAsync: vi.fn() }),
  useResolveDocComment: () => ({ isPending: false, mutate: vi.fn() }),
}));
vi.mock("@/hooks/PeopleHooks", () => ({
  usePersonLookup: () => (identity: string) => ({ user_id: identity, login: identity, display_name: "", avatar_url: "" }),
}));

const body = JSON.stringify({ type: "doc", content: [{ type: "paragraph", content: [{ type: "text", text: "one two three" }] }] });
const doc = { id: "d-1", project_id: "p-1", body } as Doc;
// Quote matches are kept per doc text for the module's life, so each repeat needs a doc text of its own.
let runs = 0;

afterEach(() => {
  vi.restoreAllMocks();
  listed = comments;
});

describe("DocCommentsSection", () => {
  // A long doc with many comments froze selection when every card parsed the whole body on every render.
  it("parses the doc's body once for all its threads, and not again while the body is the same", () => {
    const parse = vi.spyOn(JSON, "parse");
    const view = render(<DocCommentsSection doc={doc} />);
    view.rerender(<DocCommentsSection doc={{ ...doc }} />);

    expect(parse.mock.calls.filter(([text]) => text === body)).toHaveLength(1);
    expect(view.container.querySelectorAll("li[data-comment-id]")).toHaveLength(3);
  });

  // Two people commenting on a long doc re-matched every thread's quote against the whole doc on each frame.
  it("matches a quote against the doc once per doc text, not again when a comment frame lands", () => {
    const longer = { ...doc, body: body.replace("one two three", `one two three four run${++runs}`) };
    const docText = docBareText(longer.body);
    const includes = vi.spyOn(String.prototype, "includes");
    const scans = () => includes.mock.contexts.filter((c) => String(c) === docText).length;
    const view = render(<DocCommentsSection doc={longer} />);
    expect(scans()).toBe(3);

    listed = [...comments, note("four"), note("reply", { anchor: "", reply_to: "one" })];
    view.rerender(<DocCommentsSection doc={longer} />);

    expect(scans()).toBe(4);
    expect(view.container.querySelectorAll("li[data-comment-id]")).toHaveLength(4);
  });
});
