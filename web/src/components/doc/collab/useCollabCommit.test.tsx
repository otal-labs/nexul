import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { useCollabCommit } from "@/components/doc/collab/useCollabCommit";
import type { CollabSession } from "@/components/doc/collab/useCollabSession";

// A room that keeps what the hook hands it: `rename` is a peer's title arriving, `sent` the title each commit carried.
const room = () => {
  let state = () => ({ title: "", body: "" });
  let remote: (title: string) => void = () => {};
  const sent: string[] = [];
  const commit = () => void sent.push(state().title);
  const session = {
    setGetState: (next: typeof state) => { state = next; },
    setOnRemoteTitle: (next: typeof remote) => { remote = next; },
    provider: { markDirty: vi.fn(), flushCommit: commit },
  };
  return { session: session as unknown as CollabSession, sent, rename: (title: string) => remote(title), dirty: session.provider.markDirty };
};

const Title = ({ session }: { session: CollabSession }) => {
  const { title, titleInputRef, onTitleChange, confirmTitle } = useCollabCommit(session, "Ship it", "{}");
  return <textarea aria-label="Title" ref={titleInputRef} value={title} onChange={(e) => onTitleChange(e.target.value)} onBlur={confirmTitle} />;
};

describe("a title edited in a live room", () => {
  let live: ReturnType<typeof room>;
  let view: ReturnType<typeof render>;
  const box = () => screen.getByRole("textbox", { name: "Title" });

  beforeEach(() => {
    live = room();
    view = render(<Title session={live.session} />);
    box().focus();
  });

  it("follows a peer's rename under a cursor that typed nothing, and never puts the old title back", async () => {
    live.rename("Ship it on Friday");
    expect(await screen.findByDisplayValue("Ship it on Friday")).toBe(box());
    fireEvent.blur(box());
    view.unmount();
    expect(live.sent).toEqual([]);
    expect(live.dirty).not.toHaveBeenCalled();
  });

  it("keeps what is being typed when a peer renames, and commits it on blur", () => {
    fireEvent.change(box(), { target: { value: "Ship it today" } });
    live.rename("Ship it on Friday");
    expect(box()).toHaveValue("Ship it today");
    fireEvent.blur(box());
    expect(live.sent).toEqual(["Ship it today"]);
  });

  it("puts the stored title back when it was emptied, and commits nothing", () => {
    fireEvent.change(box(), { target: { value: "  " } });
    fireEvent.blur(box());
    expect(box()).toHaveValue("Ship it");
    fireEvent.change(box(), { target: { value: "" } });
    view.unmount();
    expect(live.sent).toEqual([]);
    expect(live.dirty).not.toHaveBeenCalled();
  });
});
