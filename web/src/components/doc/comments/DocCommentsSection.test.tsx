import { render } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { DocCommentsSection } from "@/components/doc/comments/DocCommentsSection";
import type { Message } from "@/models/Chat";
import type { Doc } from "@/models/Doc";

const comments: Message[] = ["one", "two", "three"].map((id) => ({
  id, conversation_id: "c-1", author_id: "u-1", author_kind: "user", body: "fix", mentions: null, created_at: "", updated_at: "", anchor: id,
}));

vi.mock("@/hooks/DocCommentHooks", () => ({
  useFetchDocComments: () => ({ data: { conversation_id: "c-1", comments }, error: null }),
  usePostDocComment: () => ({ isPending: false, mutateAsync: vi.fn() }),
  useResolveDocComment: () => ({ isPending: false, mutate: vi.fn() }),
}));
vi.mock("@/hooks/PeopleHooks", () => ({
  usePersonLookup: () => (identity: string) => ({ user_id: identity, login: identity, display_name: "", avatar_url: "" }),
}));

const body = JSON.stringify({ type: "doc", content: [{ type: "paragraph", content: [{ type: "text", text: "one two three" }] }] });
const doc = { id: "d-1", project_id: "p-1", body } as Doc;

afterEach(() => vi.restoreAllMocks());

describe("DocCommentsSection", () => {
  // A long doc with many comments froze selection when every card parsed the whole body on every render.
  it("parses the doc's body once for all its threads, and not again while the body is the same", () => {
    const parse = vi.spyOn(JSON, "parse");
    const view = render(<DocCommentsSection doc={doc} />);
    view.rerender(<DocCommentsSection doc={{ ...doc }} />);

    expect(parse.mock.calls.filter(([text]) => text === body)).toHaveLength(1);
    expect(view.container.querySelectorAll("li[data-comment-id]")).toHaveLength(3);
  });
});
