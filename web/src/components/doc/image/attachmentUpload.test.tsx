import { Editor } from "@tiptap/core";
import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { DocBodyView } from "@/components/doc/DocBodyView";
import { buildEditorExtensions } from "@/components/doc/mention/editorExtensions";
import { RichTextEditor } from "@/components/doc/RichTextEditor";
import type { FileStage } from "@/components/doc/image/fileStage";
import { bodyToMarkdown, emptyDocJson, parseBodyToJSON } from "@/utils/RichtextUtility";
import type { AttachmentOwner } from "@/models/Attachment";
import { renderWithClient } from "@/test/renderWithClient";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn(), delete: vi.fn() },
  errorMessage: vi.fn(() => "error"),
}));

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const withImage = `{"type":"doc","content":[{"type":"image","attrs":{"src":"/api/attachments/a-1","alt":"shot.png"}}]}`;

const renderEditor = (onChange: (json: string) => void, attachTo?: AttachmentOwner) =>
  renderWithClient(
    <MemoryRouter>
      <RichTextEditor value={emptyDocJson} onChange={onChange} {...(attachTo ? { attachTo } : {})} />
    </MemoryRouter>,
  );

const pasteFile = (file: File) => {
  const body = screen.getByLabelText(/doc body/i);
  return fireEvent.paste(body, {
    clipboardData: { files: [file], items: [], types: ["Files"], getData: () => "" },
  });
};

beforeEach(() => {
  vi.mocked(api.get).mockReset();
  vi.mocked(api.post).mockReset();
  vi.mocked(api.post).mockResolvedValue({ data: { chips: [] } });
  globalThis.URL.createObjectURL = vi.fn(() => "blob:shot");
});

describe("attachment upload in the editor", () => {
  it("uploads a pasted image against the owner and inserts the stored image node", async () => {
    const onChange = vi.fn();
    vi.mocked(api.post).mockImplementation(async (url: string) => {
      if (url === "/api/attachments") {
        return { data: { id: "a-9", ticket_id: "t-1", name: "image.png", content_type: "image/png", size: 3 } };
      }
      return { data: { chips: [] } };
    });
    vi.mocked(api.get).mockResolvedValue({ data: new Blob(["png"]) });
    renderEditor(onChange, { ticket_id: "t-1" });

    pasteFile(new File(["png"], "image.png", { type: "image/png" }));

    await waitFor(() => {
      const emitted = onChange.mock.calls.at(-1)?.[0] as string;
      expect(emitted).toContain('"src":"/api/attachments/a-9"');
    });
    const form = vi.mocked(api.post).mock.calls.find(([url]) => url === "/api/attachments")?.[1] as FormData;
    expect(form.get("ticket_id")).toBe("t-1");
    expect(form.get("name")).toBe("image.png");
    await waitFor(() => expect(document.querySelector('img[src="blob:shot"]')).not.toBeNull());
  });

  it("inserts a link instead of an image for non-image files", async () => {
    const onChange = vi.fn();
    vi.mocked(api.post).mockImplementation(async (url: string) => {
      if (url === "/api/attachments") {
        return { data: { id: "a-2", doc_id: "d-1", name: "spec.pdf", content_type: "application/pdf", size: 3 } };
      }
      return { data: { chips: [] } };
    });
    renderEditor(onChange, { doc_id: "d-1" });

    pasteFile(new File(["pdf"], "spec.pdf", { type: "application/pdf" }));

    await waitFor(() => {
      const emitted = onChange.mock.calls.at(-1)?.[0] as string;
      expect(emitted).toContain('"href":"/api/attachments/a-2"');
      expect(emitted).toContain("spec.pdf");
    });
  });

  describe("files dropped at a point in the text", () => {
    const at = "Alpha ".length + 1;
    const pdf = (name: string) => new File(["pdf"], name, { type: "application/pdf" });
    const bodyEditor = (options: Parameters<typeof buildEditorExtensions>[0]) =>
      new Editor({ element: document.createElement("div"), extensions: buildEditorExtensions(options), content: "<p>Alpha omega</p>" });

    // Answers each upload when told to, so an edit can land while one runs.
    const heldUploads = () => {
      const answers: (() => void)[] = [];
      vi.mocked(api.post).mockImplementation((_url, form) => {
        const name = String((form as FormData).get("name"));
        return new Promise((resolve) => answers.push(() => resolve({ data: { id: name, doc_id: "d-1", name, content_type: "application/pdf", size: 3 } })));
      });
      return async () => {
        await waitFor(() => expect(answers.length).toBeGreaterThan(0));
        answers.shift()?.();
      };
    };

    it("land there in the order dropped, after the text above them has changed", async () => {
      const answerNext = heldUploads();
      const editor = bodyEditor({ attachTo: { doc_id: "d-1" } });
      editor.commands.insertFiles([pdf("a.pdf"), pdf("b.pdf")], at);

      editor.commands.insertContentAt(0, "<p>New first line</p>");
      await answerNext();
      await waitFor(() => expect(editor.getText()).toContain("a.pdf"));
      await answerNext();

      await waitFor(() => expect(editor.getText()).toBe("New first line\n\nAlpha a.pdfb.pdfomega"));
    });

    it("land there when the text above was deleted down past the point", async () => {
      const answerNext = heldUploads();
      const editor = bodyEditor({ attachTo: { doc_id: "d-1" } });
      editor.commands.insertContentAt(0, "<p>A long first paragraph that goes away</p>");
      editor.commands.insertFiles([pdf("a.pdf")], editor.state.doc.content.size - 1);

      editor.commands.deleteRange({ from: 0, to: editor.state.doc.firstChild!.nodeSize });
      await answerNext();

      await waitFor(() => expect(editor.getText()).toBe("Alpha omegaa.pdf"));
    });

    it("land in the order dropped while a new record is still being written", () => {
      const editor = bodyEditor({ stage: { add: (file: File) => `blob:${file.name}` } as unknown as FileStage });
      editor.commands.insertFiles([pdf("a.pdf"), pdf("b.pdf")], at);
      expect(editor.getText()).toBe("Alpha a.pdfb.pdfomega");
    });
  });

  it("ignores pasted files when the editor has no owner", async () => {
    const onChange = vi.fn();
    renderEditor(onChange);

    const notHandled = pasteFile(new File(["png"], "image.png", { type: "image/png" }));
    await act(async () => {});

    expect(notHandled).toBe(true);
    expect(vi.mocked(api.post).mock.calls.filter(([url]) => url === "/api/attachments")).toHaveLength(0);
    expect(onChange).not.toHaveBeenCalled();
  });

  it("renders stored images in the read-only body through the authenticated client", async () => {
    vi.mocked(api.get).mockResolvedValue({ data: new Blob(["png"]) });
    renderWithClient(
      <MemoryRouter>
        <DocBodyView body={withImage} />
      </MemoryRouter>,
    );

    const img = await screen.findByAltText("shot.png");
    expect(img).toHaveAttribute("src", "blob:shot");
    expect(api.get).toHaveBeenCalledWith("/api/attachments/a-1", { responseType: "blob" });
  });

  it("shows a placeholder when the bytes cannot be loaded", async () => {
    vi.mocked(api.get).mockRejectedValue(new Error("gone"));
    renderWithClient(
      <MemoryRouter>
        <DocBodyView body={withImage} />
      </MemoryRouter>,
    );
    expect(await screen.findByRole("img", { name: "shot.png" })).toHaveTextContent("Image unavailable");
  });

  it("round-trips an image through markdown", () => {
    expect(bodyToMarkdown(withImage)).toBe("![shot.png](/api/attachments/a-1)");
    expect(parseBodyToJSON("![shot.png](/api/attachments/a-1)")).toMatchObject(JSON.parse(withImage));
  });
});
