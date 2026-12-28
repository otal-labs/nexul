import { Editor } from "@tiptap/core";
import { Collaboration } from "@tiptap/extension-collaboration";
import { EditorContent, useEditor } from "@tiptap/react";
import { act, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";
import * as Y from "yjs";

import { api } from "@/api/client";
import { dropBlockedUnload } from "@/components/doc/drawing/drawing";
import { openNewDrawing } from "@/components/doc/drawing/newDrawing";
import { buildEditorExtensions } from "@/components/doc/mention/editorExtensions";
import { RichTextEditor } from "@/components/doc/RichTextEditor";
import { renderWithClient } from "@/test/renderWithClient";

// Counts loads of the whiteboard library: the guard that keeps it off pages that don't draw.
const board = vi.hoisted(() => ({ loads: 0, props: null as Record<string, unknown> | null, saved: [] as { type: string; link?: unknown }[] }));

const excalidrawMock = vi.hoisted(() => async () => {
  board.loads += 1;
  const { useEffect } = await import("react");
  const sceneApi = {
    getSceneElements: () => [
      { type: "rectangle", isDeleted: false, link: "https://outside.example/login#http://localhost" },
      { type: "iframe", isDeleted: false },
    ],
    getAppState: () => ({}),
    getFiles: () => ({}),
  };
  return {
    Excalidraw: (props: { excalidrawAPI: (api: unknown) => void }) => {
      board.props = props;
      useEffect(() => props.excalidrawAPI(sceneApi), [props]);
      return <div>whiteboard</div>;
    },
    exportToBlob: async () => new Blob(["png"], { type: "image/png" }),
    serializeAsJSON: (elements: { type: string; link?: unknown }[]) => {
      board.saved = elements;
      return '{"type":"excalidraw","elements":[]}';
    },
  };
});

vi.mock("@excalidraw/excalidraw", excalidrawMock);

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  errorMessage: (error: unknown) => String(error),
}));

const bodyWith = (title: string) =>
  JSON.stringify({ type: "doc", content: [{ type: "image", attrs: { src: "/api/attachments/p-1", alt: "Drawing", title } }] });

const drawingBody = bodyWith("drawing:/api/attachments/s-1");

const ownFiles = [
  { id: "p-1", name: "drawing.png", content_type: "image/png", size: 3, uploaded_by: "u-1" },
  { id: "s-1", name: "drawing.excalidraw.json", content_type: "text/plain", size: 2, uploaded_by: "u-1" },
];

let sceneText = '{"type":"excalidraw","elements":[]}';
let listed = ownFiles;

const wrap = (ui: React.ReactNode) => renderWithClient(<MemoryRouter>{ui}</MemoryRouter>);

beforeEach(() => {
  URL.createObjectURL = vi.fn(() => "blob:drawing");
  vi.mocked(api.post).mockReset();
  vi.mocked(api.get).mockReset();
  sceneText = '{"type":"excalidraw","elements":[]}';
  listed = ownFiles;
  vi.mocked(api.get).mockImplementation(async (url: string) => {
    if (url === "/api/attachments") return { data: listed };
    if (url === "/api/attachments/s-1") return { data: sceneText };
    return { data: new Blob(["png"]) };
  });
});

// The library loads once per module graph, so a test counting its loads starts from a graph no other test has drawn in.
const freshModules = async () => {
  vi.resetModules();
  vi.doMock("@excalidraw/excalidraw", excalidrawMock);
  board.loads = 0;
  const [{ DocBodyView }, { RichTextEditor }] = await Promise.all([import("@/components/doc/DocBodyView"), import("@/components/doc/RichTextEditor")]);
  return { DocBodyView, RichTextEditor };
};

describe("drawings in a doc body", () => {
  it("shows a reader the PNG alone and never loads the whiteboard", async () => {
    const { DocBodyView } = await freshModules();
    wrap(<DocBodyView body={drawingBody} />);

    expect(await screen.findByRole("img", { name: "Drawing" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /edit drawing/i })).not.toBeInTheDocument();
    expect(board.loads).toBe(0);
  });

  it("loads the whiteboard only when an editor asks, and Save swaps in the new PNG and scene", async () => {
    const onChange = vi.fn();
    const uploaded = [
      { id: "s-2", name: "drawing.excalidraw.json", content_type: "text/plain", size: 2, uploaded_by: "u-1" },
      { id: "p-2", name: "drawing.png", content_type: "image/png", size: 3, uploaded_by: "u-1" },
    ];
    let next = 0;
    vi.mocked(api.post).mockImplementation(async () => {
      const file = uploaded[next++]!;
      listed = [...listed, file];
      return { data: file };
    });
    const { RichTextEditor } = await freshModules();
    wrap(<RichTextEditor value={drawingBody} onChange={onChange} attachTo={{ doc_id: "d-1" }} />);

    const edit = await screen.findByRole("button", { name: /edit drawing/i });
    expect(board.loads).toBe(0);
    await userEvent.click(edit);
    expect(await screen.findByText("whiteboard")).toBeInTheDocument();
    expect(board.loads).toBe(1);
    const listFetches = () => vi.mocked(api.get).mock.calls.filter(([url]) => url === "/api/attachments").length;
    const before = listFetches();
    await userEvent.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() => expect(onChange.mock.calls.at(-1)?.[0]).toContain('"src":"/api/attachments/p-2"'));
    expect(board.saved).toEqual([expect.objectContaining({ type: "rectangle", link: null })]);
    await waitFor(() => expect(listFetches()).toBeGreaterThan(before));
    expect(await screen.findByRole("button", { name: /edit drawing/i })).toBeInTheDocument();
    expect(onChange.mock.calls.at(-1)?.[0]).toContain('"title":"drawing:/api/attachments/s-2"');
    expect(api.get).toHaveBeenCalledWith("/api/attachments/s-1", { responseType: "text" });
  });

  it("lands where it was asked for, after a peer in the live room deleted the text above", async () => {
    vi.mocked(api.post).mockImplementation(async (_url, form) => ({ data: { id: String((form as FormData).get("name")), content_type: "image/png", size: 3 } }));
    const [mine, theirs] = [new Y.Doc(), new Y.Doc()];
    mine.on("update", (update: Uint8Array) => Y.applyUpdate(theirs, update, "sync"));
    theirs.on("update", (update: Uint8Array) => Y.applyUpdate(mine, update, "sync"));
    const inRoom = (doc: Y.Doc) => [
      ...buildEditorExtensions({ collab: true, attachTo: { doc_id: "d-1" } }),
      Collaboration.configure({ fragment: doc.getXmlFragment("prosemirror") }),
    ];
    const peer = new Editor({ element: document.createElement("div"), extensions: inRoom(theirs) });
    peer.commands.setContent("<p>A long first paragraph the peer takes out</p><p>Before</p><p>After</p>");
    let editor!: Editor;
    const Body = () => {
      editor = useEditor({ extensions: inRoom(mine) });
      return <EditorContent editor={editor} />;
    };
    wrap(<Body />);
    const end = editor.state.doc.content.size - editor.state.doc.lastChild!.nodeSize - 1;
    act(() => {
      editor.commands.setTextSelection(end);
      openNewDrawing(editor);
    });
    expect(await screen.findByText("whiteboard")).toBeInTheDocument();

    act(() => (board.props?.onChange as (elements: object[]) => void)([{ isDeleted: false }]));
    act(() => void peer.commands.deleteRange({ from: 0, to: peer.state.doc.firstChild!.nodeSize }));
    await userEvent.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() => expect(editor.getJSON().content?.map((n) => n.type)).toEqual(["paragraph", "image", "paragraph"]));
    expect(editor.getText({ blockSeparator: "|" })).toMatch(/^Before\|.*After$/);
    await waitFor(() => expect(screen.queryByText("whiteboard")).not.toBeInTheDocument());
  });

  it("keeps the body and the open board when saving fails", async () => {
    const onChange = vi.fn();
    vi.mocked(api.post).mockRejectedValue(new Error("file exceeds 10485760 bytes"));
    wrap(<RichTextEditor value={drawingBody} onChange={onChange} attachTo={{ doc_id: "d-1" }} />);

    await userEvent.click(await screen.findByRole("button", { name: /edit drawing/i }));
    await userEvent.click(await screen.findByRole("button", { name: "Save" }));

    await waitFor(() => expect(api.post).toHaveBeenCalledTimes(1));
    expect(screen.getByText("whiteboard")).toBeInTheDocument();
    expect(onChange.mock.calls.flat().join()).not.toContain("drawing:/api/attachments/s-2");
  });

  it.each([
    ["another host", "drawing:https://outside.example/x.json"],
    ["a protocol-relative host", "drawing://outside.example/x"],
    ["another route", "drawing:/api/anything-else"],
    ["a file of another doc", "drawing:/api/attachments/foreign-1"],
  ])("offers no Edit drawing and fetches nothing for a title naming %s", async (_name, title) => {
    wrap(<RichTextEditor value={bodyWith(title)} onChange={() => {}} attachTo={{ doc_id: "d-1" }} />);

    await screen.findByRole("img", { name: "Drawing" });
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(screen.queryByRole("button", { name: /edit drawing/i })).not.toBeInTheDocument();
    const fetched = vi.mocked(api.get).mock.calls.map(([url]) => url);
    expect(fetched.every((url) => url === "/api/attachments" || url === "/api/attachments/p-1")).toBe(true);
  });

  it("offers no Edit drawing on files no member uploaded, such as a mailed scene", async () => {
    vi.mocked(api.get).mockImplementation(async (url: string) =>
      url === "/api/attachments" ? { data: ownFiles.map((file) => ({ ...file, uploaded_by: "" })) } : { data: new Blob(["png"]) },
    );
    wrap(<RichTextEditor value={drawingBody} onChange={() => {}} attachTo={{ ticket_id: "t-1" }} />);

    await screen.findByRole("img", { name: "Drawing" });
    await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/attachments", { params: { ticket_id: "t-1" } }));
    expect(screen.queryByRole("button", { name: /edit drawing/i })).not.toBeInTheDocument();
  });

  it("opens a scene without frames, embeds, outside images or the font the build leaves out, and with embeds refused", async () => {
    sceneText = JSON.stringify({
      elements: [
        { type: "rectangle", link: "https://outside.example/login#http://localhost" },
        { type: "iframe" },
        { type: "embeddable" },
        { type: "text", fontFamily: 9 },
      ],
      files: {
        png: { dataURL: "data:image/png;base64,AAAA" },
        remote: { dataURL: "https://outside.example/track.png" },
        svg: { dataURL: "data:image/svg+xml;base64,PHN2Zz4=" },
        upperSvg: { dataURL: " DATA:image/SVG+xml;base64,PHN2Zz4=" },
      },
    });
    wrap(<RichTextEditor value={drawingBody} onChange={() => {}} attachTo={{ doc_id: "d-1" }} />);

    await userEvent.click(await screen.findByRole("button", { name: /edit drawing/i }));
    await screen.findByText("whiteboard");
    const initial = board.props?.initialData as { elements: { type: string; link?: unknown }[]; files: Record<string, unknown> };
    expect(initial.elements).toEqual([{ type: "rectangle", link: null }, { type: "text", fontFamily: 2 }]);
    expect(Object.keys(initial.files)).toEqual(["png"]);
    expect(board.props?.validateEmbeddable).toBe(false);
  });

  it("refuses to open a scene past the shape cap", async () => {
    sceneText = JSON.stringify({ elements: Array.from({ length: 20_001 }, () => ({ type: "line" })) });
    wrap(<RichTextEditor value={drawingBody} onChange={() => {}} attachTo={{ doc_id: "d-1" }} />);

    await userEvent.click(await screen.findByRole("button", { name: /edit drawing/i }));
    expect(await screen.findByRole("alert")).toHaveTextContent(/too many to open/);
    expect(screen.queryByText("whiteboard")).not.toBeInTheDocument();
  });
});

describe("dropBlockedUnload", () => {
  const listen = () => ({ addEventListener: vi.fn() });
  const noop = () => {};

  it("drops a window unload listener where the document turns unload off, so it logs no policy violation, and keeps the rest", () => {
    const add = vi.fn();
    const win = { addEventListener: add };
    dropBlockedUnload(win, { featurePolicy: { allowsFeature: (feature) => feature !== "unload" } });
    win.addEventListener("unload", noop);
    win.addEventListener("blur", noop);
    expect(add.mock.calls.map(([type]) => type)).toEqual(["blur"]);
  });

  it("leaves a browser that allows unload, or reports no policy, as it was", () => {
    const allows = listen();
    const silent = listen();
    const before = [allows.addEventListener, silent.addEventListener];
    dropBlockedUnload(allows, { featurePolicy: { allowsFeature: () => true } });
    dropBlockedUnload(silent, {});
    expect([allows.addEventListener, silent.addEventListener]).toEqual(before);
  });
});
