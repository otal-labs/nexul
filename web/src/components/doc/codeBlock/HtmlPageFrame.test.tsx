import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { afterEach, describe, expect, it, vi } from "vitest";

import { generateHTML } from "@tiptap/html";

import { htmlPageHostMessage } from "@nexul/client-core/htmlPage";

import frameFile from "../../../../public/html-page-frame.html?raw";
import { DocBodyView } from "@/components/doc/DocBodyView";
import { buildEditorExtensions } from "@/components/doc/mention/editorExtensions";
import { RichTextEditor } from "@/components/doc/RichTextEditor";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn().mockResolvedValue({ data: { chips: [] } }), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  errorMessage: vi.fn(),
}));

const page = "```html-page\n<h1>Release</h1>\n```";

const wrap = (node: React.ReactNode) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>{node}</MemoryRouter>
    </QueryClientProvider>,
  );
};

const post = (frame: HTMLIFrameElement, data: unknown, source: MessageEventSource | null = frame.contentWindow) =>
  act(() => {
    window.dispatchEvent(new MessageEvent("message", { data, source }));
  });

afterEach(() => vi.restoreAllMocks());

describe("HtmlPageFrame", () => {
  it("runs a read-only doc's page on an opaque origin, in a frame at its own address, and hides its source", async () => {
    wrap(<DocBodyView body={page} />);

    const frame = await screen.findByTitle<HTMLIFrameElement>("HTML page");
    expect(frame.getAttribute("sandbox")).toBe("allow-scripts");
    expect(frame.getAttribute("src")).toBe("/html-page-frame.html");
    expect(frame.hasAttribute("srcdoc")).toBe(false);
    expect(document.querySelector(".code-block-view__well")).toHaveClass("hidden");
  });

  it("runs a page in text that may be a stranger's only on the reader's click, named as theirs", async () => {
    wrap(<DocBodyView body={page} pageAuthor="this ticket" />);

    expect(await screen.findByText("Page from this ticket")).toBeInTheDocument();
    expect(screen.queryByTitle("HTML page")).toBeNull();

    await userEvent.click(screen.getByRole("button", { name: "Run" }));

    const frame = await screen.findByTitle<HTMLIFrameElement>("HTML page");
    expect(frame.getAttribute("allow")).toBeNull();
  });

  it("holds an image from another site in text no member wrote until the reader asks for it", async () => {
    wrap(<DocBodyView body={"![shot](https://example.com/shot.png)"} holdOutsideImages />);

    const show = await screen.findByRole("button", { name: "Show image from example.com" });
    expect(document.querySelector("img")).toBeNull();

    await userEvent.click(show);

    expect(document.querySelector("img")).toHaveAttribute("src", "https://example.com/shot.png");
  });

  it("leaves a held image's address out of the plain markup the editor draws before its node view", () => {
    const image = (src: string) => ({ type: "doc", content: [{ type: "image", attrs: { src } }] });
    const held = buildEditorExtensions({ holdOutsideImages: true });

    expect(generateHTML(image("https://example.com/shot.png"), held)).not.toContain("example.com");
    expect(generateHTML(image("/api/attachments/a1"), held)).toContain('src="/api/attachments/a1"');
    expect(generateHTML(image("https://example.com/shot.png"), buildEditorExtensions())).toContain("example.com");
  });

  it("hands the frame its page when the frame asks, and no other window", async () => {
    wrap(<DocBodyView body={page} />);
    const frame = await screen.findByTitle<HTMLIFrameElement>("HTML page");
    const handed = vi.spyOn(frame.contentWindow!, "postMessage").mockImplementation(() => {});
    const ready = { source: "nexul-html-page", type: "ready" };

    post(frame, ready, window);
    expect(handed).not.toHaveBeenCalled();

    post(frame, ready);
    expect(handed).toHaveBeenCalledWith(
      { source: "nexul-html-page-host", html: expect.stringMatching(/<style id="nexul-html-page">.*--foreground:.*<\/style>.*<h1>Release<\/h1>/s) },
      "*",
    );
  });

  it("speaks the words the frame's own file speaks", () => {
    expect(frameFile).toContain(`"${htmlPageHostMessage("").source}"`);
    expect(frameFile).toContain('{ source: "nexul-html-page", type: "ready" }');
  });

  it("lets the frame's file become a page only on an opaque origin, whatever headers it was served with", () => {
    const listener = frameFile.slice(frameFile.indexOf("function take(event) {") + "function take(event) {".length);
    const firstStatement = listener.split("\n").map((line) => line.trim()).find((line) => line !== "" && !line.startsWith("//"));
    expect(firstStatement).toBe('if (self.origin !== "null") return;');
  });

  it("folds a written page's source while editing until it is asked for", async () => {
    wrap(<RichTextEditor value={page} onChange={() => {}} />);
    await screen.findByTitle("HTML page");
    expect(document.querySelector(".code-block-view pre")).toHaveClass("hidden");

    await userEvent.click(screen.getByRole("button", { name: "Show code" }));

    expect(document.querySelector(".code-block-view pre")).not.toHaveClass("hidden");
    expect(screen.getByTitle("HTML page")).toBeInTheDocument();
  });

  it("opens a new, empty page on its source so it can be written", () => {
    wrap(<RichTextEditor value={"```html-page\n```"} onChange={() => {}} />);

    expect(document.querySelector(".code-block-view pre")).not.toHaveClass("hidden");
    expect(screen.queryByRole("button", { name: "Show code" })).toBeNull();
  });

  it("draws no frame for an empty page", () => {
    wrap(<DocBodyView body={"```html-page\n```"} />);

    expect(screen.queryByTitle("HTML page")).toBeNull();
  });

  it("fits its height to what its own page reports, never another window's", async () => {
    wrap(<DocBodyView body={page} />);
    const frame = await screen.findByTitle<HTMLIFrameElement>("HTML page");

    post(frame, { source: "nexul-html-page", type: "height", height: 320 });
    post(frame, { source: "nexul-html-page", type: "height", height: 900 }, window);

    expect(frame.style.height).toBe("320px");
  });

  it("opens a link only while the reader is using the frame", async () => {
    const open = vi.spyOn(window, "open").mockReturnValue(null);
    wrap(<DocBodyView body={page} />);
    const frame = await screen.findByTitle<HTMLIFrameElement>("HTML page");
    const link = { source: "nexul-html-page", type: "link", url: "https://example.com/notes" };

    post(frame, link);
    expect(open).not.toHaveBeenCalled();

    vi.spyOn(document, "activeElement", "get").mockReturnValue(frame);
    post(frame, link);
    expect(open).toHaveBeenCalledWith("https://example.com/notes", "_blank", "noopener,noreferrer");
  });
});
