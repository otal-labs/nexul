import { Editor } from "@tiptap/core";
import { Node } from "@tiptap/pm/model";
import Collaboration from "@tiptap/extension-collaboration";
import StarterKit from "@tiptap/starter-kit";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";
import * as Y from "yjs";

import { textMax } from "@nexul/client-core/textLimits";

import { api } from "@/api/client";
import { RichTextEditor } from "@/components/doc/RichTextEditor";
import { RelayCollabProvider } from "@/lib/collab/provider";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { bodyToMarkdown, emptyDocJson, isStructuredBody } from "@/utils/RichtextUtility";
import { renderWithClient } from "@/test/renderWithClient";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  errorMessage: vi.fn(),
}));

const structured = `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Hello world"}]}]}`;

const withMention = `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"see "},{"type":"mention","attrs":{"type":"ticket","id":"t-1","label":"Fix the bug"}},{"type":"text","text":" now"}]}]}`;

const trailingImage = "Intro\n\n![x](https://example.com/x.png)";

// The provider never connects: a seeding editor only runs the seed, and a joining one only reads the doc it is given.
const renderCollabEditor = (
  value: string,
  onChange: (json: string) => void,
  doc = new Y.Doc(),
  seed = true,
  beforeMount: (provider: RelayCollabProvider) => void = () => {},
  onHeadingsChange?: (headings: { id: string; text: string; level: number }[]) => void,
) => {
  const provider = new RelayCollabProvider({ url: "ws://test/collab", doc });
  beforeMount(provider);
  return renderWithClient(
    <MemoryRouter>
      <RichTextEditor
        value={value}
        onChange={onChange}
        {...(onHeadingsChange ? { onHeadingsChange } : {})}
        collab={{ doc, provider, user: { name: "Ann", color: "#3b82f6" }, seed: seed ? value : "" }}
      />
    </MemoryRouter>,
  );
};

const renderEditor = (
  value: string,
  onChange: (json: string) => void = () => {},
  onHeadingsChange?: (headings: { id: string; text: string; level: number }[]) => void,
) =>
  renderWithClient(
    <MemoryRouter>
      <RichTextEditor value={value} onChange={onChange} {...(onHeadingsChange ? { onHeadingsChange } : {})} />
    </MemoryRouter>,
  );

// jsdom has no native selection extension, so Shift+Arrow never creates a
// non-empty ProseMirror selection; Mod-a (the keymap's selectAll) does.
const selectAll = async (user: ReturnType<typeof userEvent.setup>, word: string) => {
  const body = screen.getByLabelText(/doc body/i);
  await user.click(body);
  await user.keyboard(word);
  await user.keyboard("{Control>}a{/Control}");
};

beforeEach(() => {
  vi.mocked(api.get).mockReset();
  vi.mocked(api.post).mockReset();
  vi.mocked(api.post).mockResolvedValue({ data: { chips: [] } });
});

describe("RichTextEditor", () => {
  describe("near the 2 MB a body holds", () => {
    const long = (bytes: number) => `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"${"a".repeat(bytes)}"}]}]}`;
    const frame = long(0).length;

    it("says so before the limit, and turns away the key that would pass it without losing what is there", async () => {
      const user = userEvent.setup();
      const onChange = vi.fn();
      renderEditor(long(textMax - frame - 2), onChange);
      expect(await screen.findByText("Close to the 2 MB limit.")).toBeInTheDocument();
      await user.click(screen.getByLabelText(/doc body/i));
      await user.keyboard("xyz");
      expect(await screen.findByText("That goes past the 2 MB limit.")).toBeInTheDocument();
      expect(onChange.mock.lastCall?.[0]).toHaveLength(textMax);
    });

    it("turns away bold on everything, which adds to what is saved and nothing to the text's length", async () => {
      const user = userEvent.setup();
      const onChange = vi.fn();
      renderEditor(long(textMax - frame - 2), onChange);
      await user.click(screen.getByLabelText(/doc body/i));
      await user.keyboard("{Control>}a{/Control}{Control>}b{/Control}");
      expect(await screen.findByText("That goes past the 2 MB limit.")).toBeInTheDocument();
      expect(onChange).not.toHaveBeenCalled();
    });

    it("loads a body saved before the limit whole, and takes only cuts", async () => {
      const user = userEvent.setup();
      const onChange = vi.fn();
      renderEditor(long(textMax + 50), onChange);
      expect(await screen.findByText("Past the 2 MB limit. It saves again once it is under.")).toBeInTheDocument();
      await user.click(screen.getByLabelText(/doc body/i));
      await user.keyboard("x");
      expect(onChange).not.toHaveBeenCalled();
      await user.keyboard("{Control>}a{/Control}{Backspace}");
      expect(onChange).toHaveBeenLastCalledWith(emptyDocJson);
    });
  });

  it("drops the empty-state hint once the empty line becomes a list, so the hint never covers it", async () => {
    const user = userEvent.setup();
    renderEditor(emptyDocJson);
    await user.click(screen.getByLabelText(/doc body/i));
    await user.keyboard("- ");
    expect(screen.queryByText("Start writing…")).not.toBeInTheDocument();
  });

  it("applies a mark from the bubble and emits canonical JSON", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    renderEditor(emptyDocJson, onChange);

    await selectAll(user, "Hello");
    await user.click(await screen.findByRole("button", { name: "Bold" }));

    await waitFor(() => {
      expect(screen.getByRole("button", { name: "Bold" })).toHaveAttribute("aria-pressed", "true");
    });
    const emitted = onChange.mock.calls.at(-1)?.[0] as string;
    expect(isStructuredBody(emitted)).toBe(true);
    expect(emitted).toContain('"bold"');
    expect(emitted).toContain("Hello");
  });

  it("converts the paragraph to a heading from the bubble", async () => {
    const user = userEvent.setup();
    renderEditor(structured);

    const body = screen.getByLabelText(/doc body/i);
    await user.click(body);
    await user.keyboard("{Control>}a{/Control}");
    const h1 = await screen.findByRole("button", { name: "Heading 1" });

    // Block conversions move the selection (isActive reads the caret), so assert on
    // the produced DOM instead of aria-pressed; fireEvent clicks still work once the
    // bubble hides behind the new block.
    fireEvent.click(h1);
    await waitFor(() => {
      const heading = document.querySelector(".tiptap h1");
      expect(heading).not.toBeNull();
      expect(heading?.textContent).toBe("Hello world");
    });
  });

  it("renders existing mention nodes as live chips and resolves them in one batch", async () => {
    renderEditor(withMention);

    await waitFor(() => {
      const chip = document.querySelector('span[data-mention-type="ticket"]');
      expect(chip).not.toBeNull();
      expect(chip?.getAttribute("data-mention-id")).toBe("t-1");
    });
    expect(api.post).toHaveBeenCalledWith("/api/mentions/resolve", {
      refs: [{ type: "ticket", id: "t-1" }],
    });
  });

  it("finds a workspace member on @ and inserts them as a chip showing their display name", async () => {
    useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
    const nor = { user_id: "u-nor", login: "norwooddev", display_name: "Nor Wood", avatar_url: "" };
    vi.mocked(api.get).mockImplementation(async (url: string) => {
      if (url === "/api/mentions/search") {
        return { data: { results: [{ type: "person", id: nor.user_id, title: nor.display_name, login: nor.login, can_open: true }] } };
      }
      if (url === "/api/workspaces/ws-1/people") return { data: { people: [nor] } };
      throw new Error(`unexpected GET ${url}`);
    });
    const user = userEvent.setup();
    const onChange = vi.fn();
    renderEditor(emptyDocJson, onChange);

    await user.click(screen.getByLabelText(/doc body/i));
    await user.keyboard("@nor");
    await user.click(await screen.findByRole("option", { name: /Nor Wood/ }));

    await waitFor(() => {
      expect(document.querySelector('span[data-mention-type="person"]')?.textContent).toBe("Nor Wood");
    });
    expect(api.get).toHaveBeenCalledWith("/api/mentions/search", { params: { q: "nor", limit: 8, workspace_id: "ws-1" } });
    const emitted = JSON.parse(onChange.mock.calls.at(-1)?.[0] as string);
    expect(emitted.content[0].content[0].attrs).toMatchObject({ type: "person", id: "u-nor", label: "norwooddev" });
  });

  it("shows a person mention no longer in People as @unknown", async () => {
    useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
    vi.mocked(api.get).mockResolvedValue({ data: { people: [] } });
    renderEditor(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"mention","attrs":{"type":"person","id":"u-gone","label":"gone"}}]}]}`);

    await waitFor(() => {
      expect(document.querySelector('span[data-mention-type="person"]')?.textContent).toBe("@unknown");
    });
  });

  it("hides the bubble once the selection is gone", async () => {
    const user = userEvent.setup();
    renderEditor(emptyDocJson);

    await selectAll(user, "Hello");
    expect(await screen.findByRole("button", { name: "Bold" })).toBeVisible();
    // jsdom has no native caret movement, but PM's keymap binds Backspace to
    // deleteSelection, which collapses the selection; the bubble plugin removes the
    // element entirely (not just hides it), so the query below resolves to null.
    await user.keyboard("{Backspace}");

    await waitFor(() => {
      expect(screen.queryByRole("button", { name: "Bold" })).not.toBeInTheDocument();
    });
  });

  it("opens the insert menu on '/' and turns the line into a heading", async () => {
    const user = userEvent.setup();
    renderEditor(emptyDocJson);

    const body = screen.getByLabelText(/doc body/i);
    await user.click(body);
    await user.keyboard("/head");

    const h1 = await screen.findByRole("option", { name: "Heading 1" });
    await user.click(h1);

    await waitFor(() => {
      const heading = document.querySelector(".tiptap h1");
      expect(heading).not.toBeNull();
      expect(heading?.textContent).toBe("");
    });
  });

  it("shows the gutter '+' only on the current empty line of a focused body", async () => {
    const user = userEvent.setup();
    renderEditor(emptyDocJson);

    expect(document.querySelector(".plus-menu-button")).toHaveStyle({ display: "none" });
    const body = screen.getByLabelText(/doc body/i);
    await user.click(body);
    expect(document.querySelector(".plus-menu-button")).toHaveStyle({ display: "flex" });

    await user.click(document.body);
    await waitFor(() => {
      expect(document.querySelector(".plus-menu-button")).toHaveStyle({ display: "none" });
    });

    await user.click(body);
    await user.keyboard("Hello");
    await waitFor(() => {
      expect(document.querySelector(".plus-menu-button")).toHaveStyle({ display: "none" });
    });
  });

  it("reports the live heading outline as it's typed, not the doc's initial snapshot", async () => {
    const user = userEvent.setup();
    const onHeadingsChange = vi.fn();
    renderEditor(emptyDocJson, () => {}, onHeadingsChange);

    const body = screen.getByLabelText(/doc body/i);
    await user.click(body);
    await user.keyboard("/h1{Enter}Overview");

    await waitFor(() => {
      const last = onHeadingsChange.mock.calls.at(-1)?.[0];
      expect(last).toEqual([{ id: "overview", text: "Overview", level: 1 }]);
    });
  });

  it("serializes the doc once per edit and not at all when only the selection moves", async () => {
    const user = userEvent.setup();
    renderEditor(structured);
    const body = screen.getByLabelText(/doc body/i);
    await user.click(body);
    const toJSON = vi.spyOn(Node.prototype, "toJSON");
    const serialized = () => toJSON.mock.contexts.filter((node) => (node as Node).type.name === "doc").length;

    await user.keyboard("!");
    expect(serialized()).toBe(1);

    toJSON.mockClear();
    await user.keyboard("{Control>}a{/Control}");
    expect(serialized()).toBe(0);
    toJSON.mockRestore();
  });

  it.each([
    ["puts what was kept from a lost room in as an edit once the room shows the saved text", "saved", "saved and typed", 0],
    ["hands it back when somebody typed there first", "saved by Bob", "saved by Bob", 1],
  ])("%s", async (_name, inRoom, shown, refused) => {
    const body = (text: string) => `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"${text}"}]}]}`;
    const room = new Y.Doc();
    const [paragraph, onKeptRefused] = [new Y.XmlElement("paragraph"), vi.fn()];
    paragraph.insert(0, [new Y.XmlText(inRoom)]);
    room.getXmlFragment("prosemirror").insert(0, [paragraph]);
    const provider = new RelayCollabProvider({ url: "ws://test/collab", doc: room });
    renderWithClient(
      <MemoryRouter>
        <RichTextEditor value={body("saved")} onChange={vi.fn()} collab={{ doc: room, provider, user: { name: "Ann", color: "#3b82f6" }, seed: "", kept: body("saved and typed"), onKeptRefused }} />
      </MemoryRouter>,
    );
    await waitFor(() => expect(provider.dirty || onKeptRefused.mock.calls.length > 0).toBe(true));
    expect(screen.getByLabelText(/doc body/i)).toHaveTextContent(shown);
    expect(onKeptRefused).toHaveBeenCalledTimes(refused);
    expect(provider.dirty).toBe(refused === 0);
  });

  it("reports a live room whose text was all deleted, and nothing for one still waiting for its seed", async () => {
    const emptied = new Y.Doc();
    emptied.getXmlFragment("prosemirror").insert(0, [new Y.XmlElement("paragraph")]);
    const [ofEmptied, ofWaiting] = [vi.fn(), vi.fn()];
    renderCollabEditor(structured, ofWaiting, new Y.Doc(), false);
    renderCollabEditor(structured, ofEmptied, emptied, false);
    await waitFor(() => expect(ofEmptied).toHaveBeenCalledWith(emptyDocJson));
    expect(ofWaiting).not.toHaveBeenCalled();
  });

  it("never reports an empty outline while a collab body with headings loads", async () => {
    const onHeadingsChange = vi.fn();
    const body = `{"type":"doc","content":[{"type":"heading","attrs":{"level":1},"content":[{"type":"text","text":"One"}]},{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"Two"}]}]}`;
    renderCollabEditor(body, () => {}, new Y.Doc(), true, () => {}, onHeadingsChange);

    await waitFor(() => expect(onHeadingsChange).toHaveBeenCalled());
    for (const [outline] of onHeadingsChange.mock.calls) expect(outline).toHaveLength(2);
  });

  it.each([
    {
      path: "the initial value",
      mount: (onChange: (json: string) => void) => renderEditor(trailingImage, onChange),
    },
    {
      path: "the collab seed",
      mount: (onChange: (json: string) => void) => renderCollabEditor(trailingImage, onChange),
    },
  ])("keeps a trailing image when typing after tabbing in, with the body loaded by $path", async ({ mount }) => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    mount(onChange);
    await screen.findByAltText("x");

    await user.tab();
    await user.keyboard("typed");

    await waitFor(() => expect(onChange.mock.calls.at(-1)?.[0]).toContain("typed"));
    const body = onChange.mock.calls.at(-1)?.[0] as string;
    expect(body).toContain('"type":"image"');
  });

  it("stores a ticked task item as the same markdown a person would type", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    renderEditor("- [ ] one\n- [x] two", onChange);

    const [first] = await screen.findAllByRole("checkbox");
    await user.click(first as HTMLElement);

    await waitFor(() => expect(onChange).toHaveBeenCalled());
    expect(bodyToMarkdown(onChange.mock.calls.at(-1)?.[0] as string).trimEnd()).toBe("- [x] one\n- [x] two");
  });

  describe("a room saved with \"[ ] \" bullets", () => {
    const oldRoom = () => {
      const room = new Y.Doc();
      const old = new Editor({
        extensions: [StarterKit.configure({ undoRedo: false }), Collaboration.configure({ fragment: room.getXmlFragment("prosemirror") })],
      });
      old.commands.setContent({
        type: "doc",
        content: [
          { type: "paragraph", content: [{ type: "text", text: "Plan" }] },
          {
            type: "bulletList",
            content: ["[ ] one", "[x] two", "plain"].map((text) => ({
              type: "listItem",
              content: [{ type: "paragraph", content: [{ type: "text", text }] }],
            })),
          },
        ],
      });
      old.destroy();
      return room;
    };

    it("becomes task items when the writer is alone, and the stored body keeps them", async () => {
      const onChange = vi.fn();
      renderCollabEditor("", onChange, oldRoom(), false);

      const boxes = await screen.findAllByRole("checkbox");
      expect(boxes.map((b) => (b as HTMLInputElement).checked)).toEqual([false, true]);
      await waitFor(() => expect(onChange).toHaveBeenCalled());
      expect(bodyToMarkdown(onChange.mock.calls.at(-1)?.[0] as string).trimEnd()).toBe("Plan\n\n- [ ] one\n- [x] two\n\n- plain");
    });

    it("is left alone while another editor is in the room", async () => {
      const onChange = vi.fn();
      let awareness: RelayCollabProvider["awareness"] | undefined;
      renderCollabEditor("", onChange, oldRoom(), false, (provider) => {
        awareness = provider.awareness;
        provider.awareness.states.set(7, { user: { name: "Bea", activity: "editing" } });
      });
      await screen.findByText("[x] two");

      // An awareness change schedules the conversion on a timer; run that timer now so the peer check has certainly happened.
      const changed = { added: [], updated: [7], removed: [] };
      vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
      try {
        awareness!.emit("change", [changed, "test"]);
        vi.advanceTimersByTime(0);
      } finally {
        vi.useRealTimers();
      }
      expect(screen.queryByRole("checkbox")).not.toBeInTheDocument();
      expect(onChange.mock.calls.some(([json]) => (json as string).includes("taskList"))).toBe(false);

      awareness!.states.delete(7);
      awareness!.emit("change", [{ added: [], updated: [], removed: [7] }, "test"]);
      expect(await screen.findAllByRole("checkbox")).toHaveLength(2);
    });
  });

  it("opens a body holding a block it doesn't know with every word there, and saves none of them away", async () => {
    const onChange = vi.fn();
    const callout = { type: "callout", content: [{ type: "paragraph", content: [{ type: "text", text: "from a newer version" }] }] };
    renderCollabEditor(JSON.stringify({ type: "doc", content: [{ type: "paragraph", content: [{ type: "text", text: "saved" }] }, callout] }), onChange);
    await waitFor(() => expect(screen.getByLabelText(/doc body/i)).toHaveTextContent("from a newer version"));
    expect(screen.getByLabelText(/doc body/i)).toHaveTextContent("saved");
    expect(onChange.mock.lastCall?.[0]).toContain("from a newer version");
  });

  it("seeds a block that holds what it may not as code, which the next visitor's room would delete without a word", async () => {
    const paragraph = (...content: unknown[]) => ({ type: "paragraph", content });
    const words = (text: string) => ({ type: "text", text });
    const seeded = new Y.Doc();
    const first = renderCollabEditor(JSON.stringify({ type: "doc", content: [paragraph(words("before")), paragraph(paragraph(words("inner words")))] }), () => {}, seeded);
    await waitFor(() => expect(screen.getByLabelText(/doc body/i)).toHaveTextContent("inner words"));
    const room = Y.encodeStateAsUpdate(seeded);
    first.unmount();

    const joined = new Y.Doc();
    Y.applyUpdate(joined, room);
    const onChange = vi.fn();
    renderCollabEditor("", onChange, joined, false);
    await waitFor(() => expect(onChange.mock.lastCall?.[0]).toContain("before"));
    expect(onChange.mock.lastCall?.[0]).toContain("inner words");
  });

  it("seeds a checklist body into a room that the next visitor can read and edit", async () => {
    const seeded = new Y.Doc();
    const first = renderCollabEditor("## Why\n\n- [ ] one\n- [x] two\n", () => {}, seeded);
    await screen.findAllByRole("checkbox");
    first.unmount();

    const joined = new Y.Doc();
    Y.applyUpdate(joined, Y.encodeStateAsUpdate(seeded));
    const user = userEvent.setup();
    const onChange = vi.fn();
    renderCollabEditor("", onChange, joined, false);

    const boxes = await screen.findAllByRole("checkbox");
    expect(boxes.map((b) => (b as HTMLInputElement).checked)).toEqual([false, true]);
    const body = screen.getByLabelText(/doc body/i);
    expect(body).toHaveAttribute("contenteditable", "true");
    await user.click(body);
    await user.keyboard("typed");
    await waitFor(() => expect(onChange.mock.calls.at(-1)?.[0]).toContain("typed"));
  });
});
