import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ComponentProps } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { AttachmentsSection } from "@/components/attachment/AttachmentsSection";
import { api } from "@/api/client";
import { getMyRoleKey } from "@/hooks/WorkspaceHooks";
import type { Attachment, AttachmentOwner } from "@/models/Attachment";
import { useWorkspaceStore } from "@/stores/workspaceStore";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn(), delete: vi.fn() },
  errorMessage: vi.fn(() => "error"),
}));

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const confirmOpen = vi.fn();
vi.mock("@/hooks/useConfirmationDialog", () => ({
  useConfirmationDialog: () => ({ open: confirmOpen }),
}));

const image: Attachment = {
  id: "a-1",
  ticket_id: "t-1",
  name: "shot.png",
  content_type: "image/png",
  size: 2048,
  uploaded_by: "user-1",
  created_at: new Date().toISOString(),
};

const pdf: Attachment = { ...image, id: "a-2", name: "spec.pdf", content_type: "application/pdf", size: 5 * 1024 * 1024 };

let grants: string[] = [];
let showLocked = false;

const renderSection = (permissions: string[] = ["tickets:write"], owner: AttachmentOwner = { ticket_id: "t-1" }) => {
  grants = permissions;
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  client.setQueryData([getMyRoleKey, "ws-1"], { role_name: "Member", permissions });
  return render(
    <QueryClientProvider client={client}>
      <AttachmentsSection owner={owner as ComponentProps<typeof AttachmentsSection>["owner"]} />
    </QueryClientProvider>,
  );
};

beforeEach(() => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1", selectedProjectId: "" });
  showLocked = false;
  vi.mocked(api.get).mockReset();
  vi.mocked(api.post).mockReset();
  vi.mocked(api.delete).mockReset();
  confirmOpen.mockReset();
  globalThis.URL.createObjectURL = vi.fn(() => "blob:shot");
  globalThis.URL.revokeObjectURL = vi.fn();
  vi.mocked(api.get).mockImplementation(async (url: string) => {
    if (url === "/api/attachments") return { data: [image, pdf] };
    if (url === "/api/workspaces/ws-1/me") return { data: { role_name: "Member", permissions: grants, show_locked_actions: showLocked } };
    return { data: new Blob(["png"]) };
  });
});

describe("AttachmentsSection", () => {
  // A ticket can hold hundreds of screenshots, and a thumbnail downloads the whole picture.
  it("fetches only the pictures near what its pane shows, one row at a time as they come near", async () => {
    const pictures = Array.from({ length: 200 }, (_, i) => ({ ...image, id: `a-${i}`, name: `shot-${i}.png` }));
    vi.mocked(api.get).mockImplementation(async (url: string) => ({ data: url === "/api/attachments" ? pictures : new Blob(["png"]) }));
    const watched = new Map<Element, { near: () => void; root: unknown }>();
    vi.stubGlobal("IntersectionObserver", class {
      constructor(private readonly report: (entries: unknown[]) => void, private readonly options: IntersectionObserverInit) {}
      observe(target: Element) {
        watched.set(target, { near: () => this.report([{ target, isIntersecting: true }]), root: this.options.root });
        this.report([{ target, isIntersecting: false }]);
      }
      disconnect() {}
    });
    const fetched = () => vi.mocked(api.get).mock.calls.map(([url]) => url).filter((url) => url.startsWith("/api/attachments/"));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <div data-testid="pane" style={{ overflowY: "auto" }}>
          <AttachmentsSection owner={{ ticket_id: "t-1" }} />
        </div>
      </QueryClientProvider>,
    );
    await screen.findByText("shot-199.png");
    expect(fetched()).toEqual([]);
    expect(new Set([...watched.values()].map((row) => row.root))).toEqual(new Set([screen.getByTestId("pane")]));

    const rows = screen.getAllByRole("listitem");
    act(() => rows.slice(0, 3).forEach((row) => watched.get(row)?.near()));
    await waitFor(() => expect(rows[2]?.querySelector("img")).not.toBeNull());
    expect(fetched()).toEqual(["/api/attachments/a-0", "/api/attachments/a-1", "/api/attachments/a-2"]);
    vi.unstubAllGlobals();
  });

  it("lists files with size, a thumbnail for images, and a count", async () => {
    renderSection();
    expect(await screen.findByText("shot.png")).toBeInTheDocument();
    expect(screen.getByText("spec.pdf")).toBeInTheDocument();
    expect(screen.getByText(/2 KB/)).toBeInTheDocument();
    expect(screen.getByText(/5\.0 MB/)).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: /Attachments\s*2/ })).toBeInTheDocument();
    await waitFor(() => expect(document.querySelector('img[src="blob:shot"]')).not.toBeNull());
    expect(api.get).toHaveBeenCalledWith("/api/attachments", { params: { ticket_id: "t-1" } });
    // Only the image row fetches bytes for its thumbnail.
    expect(vi.mocked(api.get).mock.calls.filter(([url]) => url === "/api/attachments/a-1")).toHaveLength(1);
    expect(vi.mocked(api.get).mock.calls.filter(([url]) => url === "/api/attachments/a-2")).toHaveLength(0);
  });

  it("shows the empty state when there are no files", async () => {
    vi.mocked(api.get).mockResolvedValue({ data: [] });
    renderSection();
    expect(await screen.findByText(/No files yet/)).toBeInTheDocument();
  });

  it("uploads a picked file against the owner", async () => {
    const user = userEvent.setup();
    vi.mocked(api.post).mockResolvedValue({ data: image });
    renderSection();
    await screen.findByText("shot.png");

    const file = new File(["png"], "new.png", { type: "image/png" });
    await user.upload(screen.getByLabelText("Attachment file"), file);

    await waitFor(() => expect(api.post).toHaveBeenCalledOnce());
    const form = vi.mocked(api.post).mock.calls[0]?.[1] as FormData;
    expect(form.get("ticket_id")).toBe("t-1");
    expect(form.get("file")).toBe(file);
  });

  it.each([
    ["a doc", { doc_id: "d-1" }, "tickets:write", "docs:write"],
    ["a ticket", { ticket_id: "t-1" }, "docs:write", "tickets:write"],
    ["a memory", { memory_id: "m-1" }, "tickets:write", "memories:write"],
  ] as const)("offers upload and delete on %s only with that owner's write permission", async (_name, owner, other, needed) => {
    const wrong = renderSection(["docs:read", other], owner);
    await screen.findByText("shot.png");
    expect(screen.queryByRole("button", { name: "Add attachment" })).not.toBeInTheDocument();
    expect(screen.queryByLabelText("Attachment file")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Download spec.pdf" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Delete spec.pdf" })).not.toBeInTheDocument();
    wrong.unmount();

    renderSection([needed], owner);
    await screen.findByText("shot.png");
    expect(screen.getByRole("button", { name: "Add attachment" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Delete spec.pdf" })).toBeInTheDocument();
  });

  it("locks upload and delete with the reason where the viewer's role shows locked actions", async () => {
    showLocked = true;
    renderSection(["tickets:read"]);
    await screen.findByText("shot.png");

    for (const name of ["Add attachment", "Delete spec.pdf"]) {
      const control = screen.getByRole("button", { name });
      expect(control).toHaveAttribute("aria-disabled", "true");
      expect(control).toHaveAccessibleDescription(name === "Add attachment" ? "Your role can't attach files" : "Your role can't delete files");
    }
    expect(screen.queryByLabelText("Attachment file")).not.toBeInTheDocument();
  });

  it("deletes after confirmation and not when cancelled", async () => {
    const user = userEvent.setup();
    vi.mocked(api.delete).mockResolvedValue({});
    renderSection();
    await screen.findByText("shot.png");

    confirmOpen.mockResolvedValueOnce(false);
    await user.click(screen.getByRole("button", { name: "Delete spec.pdf" }));
    expect(api.delete).not.toHaveBeenCalled();

    confirmOpen.mockResolvedValueOnce(true);
    await user.click(screen.getByRole("button", { name: "Delete spec.pdf" }));
    await waitFor(() => expect(api.delete).toHaveBeenCalledWith("/api/attachments/a-2"));
  });

  it("downloads a file through the authenticated client", async () => {
    const user = userEvent.setup();
    const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});
    renderSection();
    await screen.findByText("spec.pdf");

    await user.click(screen.getByRole("button", { name: "Download spec.pdf" }));

    await waitFor(() => expect(click).toHaveBeenCalledOnce());
    expect(api.get).toHaveBeenCalledWith("/api/attachments/a-2", { responseType: "blob" });
    click.mockRestore();
  });

  it("opens a file's preview from its name", async () => {
    const user = userEvent.setup();
    renderSection();
    await user.click(await screen.findByRole("button", { name: "spec.pdf" }));

    expect(await screen.findByRole("dialog", { name: "spec.pdf" })).toBeInTheDocument();
    expect(await screen.findByTitle("spec.pdf")).toHaveAttribute("src", "blob:shot");
  });
});
