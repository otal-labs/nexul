import { QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { ChatComposer } from "@/components/chat/ChatComposer";
import { useAgentStreamStore } from "@/stores/agentStreamStore";
import { useChatDraftStore } from "@/stores/chatDraftStore";
import { renderWithClient, testClient } from "@/test/renderWithClient";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn(), delete: vi.fn() },
  errorMessage: vi.fn(() => "error"),
}));

const toast = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn() }));
vi.mock("sonner", () => ({ toast }));

const people = {
  people: [
    { user_id: "u1", login: "oscar", display_name: "", avatar_url: "" },
    { user_id: "u2", login: "olive", display_name: "", avatar_url: "" },
    { user_id: "u3", login: "alice@example.com", display_name: "Alice", avatar_url: "" },
  ],
};

const renderComposer = (onSend = vi.fn(async () => {})) => {
  const client = testClient();
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  const result = render(
    <ChatComposer workspaceId="ws-1" conversationId="c-1" onSend={onSend} />,
    { wrapper },
  );
  return { ...result, onSend };
};

const pngFile = (name = "shot.png") => new File(["png"], name, { type: "image/png" });

beforeEach(() => {
  useChatDraftStore.setState({ drafts: {}, attachments: {} });
  useAgentStreamStore.setState({ streams: {}, queued: {} });
  vi.mocked(api.get).mockReset();
  vi.mocked(api.get).mockResolvedValue({ data: people });
  vi.mocked(api.post).mockReset();
  vi.mocked(api.delete).mockReset();
  vi.mocked(api.delete).mockResolvedValue({ data: undefined });
  toast.success.mockReset();
  toast.error.mockReset();
  globalThis.URL.createObjectURL = vi.fn(() => "blob:preview");
  globalThis.URL.revokeObjectURL = vi.fn();
});

describe("ChatComposer", () => {
  it("keeps each conversation's unsent text when switching away and back", async () => {
    const user = userEvent.setup();
    const { rerender, unmount, onSend } = renderComposer();
    await user.type(screen.getByLabelText("Message"), "half a thought");
    rerender(<ChatComposer workspaceId="ws-1" conversationId="c-2" onSend={onSend} />);
    expect(screen.getByLabelText("Message")).toHaveValue("");
    unmount();
    renderComposer(onSend);
    expect(screen.getByLabelText("Message")).toHaveValue("half a thought");
  });

  it("keeps a picture with the conversation it was added to, never in another's composer", async () => {
    const user = userEvent.setup();
    vi.mocked(api.post).mockResolvedValue({ data: { id: "a-1", name: "shot.png", content_type: "image/png" } });
    const { rerender, unmount, onSend } = renderComposer();
    await user.upload(screen.getByLabelText("Choose image files"), pngFile());
    expect(await screen.findByRole("button", { name: "Remove shot.png" })).toBeInTheDocument();

    rerender(<ChatComposer workspaceId="ws-1" conversationId="c-2" onSend={onSend} />);
    expect(screen.queryByRole("button", { name: "Remove shot.png" })).not.toBeInTheDocument();
    await user.type(screen.getByLabelText("Message"), "for c-2{Enter}");
    await waitFor(() => expect(onSend).toHaveBeenCalledWith("for c-2", false));

    unmount();
    renderComposer(onSend);
    expect(screen.getByRole("button", { name: "Remove shot.png" })).toBeInTheDocument();
  });

  it("sends the trimmed body on Enter and clears the input", async () => {
    const user = userEvent.setup();
    const { onSend } = renderComposer();
    const input = screen.getByLabelText("Message");
    await user.type(input, "  hello team  ");
    await user.keyboard("{Enter}");
    await waitFor(() => expect(onSend).toHaveBeenCalledWith("hello team", false));
    expect(input).toHaveValue("");
  });

  it.each(["{Control>}{Enter}{/Control}", "{Meta>}{Enter}{/Meta}"])("queues the message behind the Agent's turn on %s", async (keys) => {
    const user = userEvent.setup();
    const { onSend } = renderComposer();
    await user.type(screen.getByLabelText("Message"), "@Agent after that");
    await user.keyboard(keys);
    await waitFor(() => expect(onSend).toHaveBeenCalledWith("@Agent after that", true));
  });

  it("a failed send hands the text back above what was typed since", async () => {
    let refuse = () => {};
    const { onSend } = renderComposer(vi.fn(() => new Promise<void>((_, reject) => (refuse = () => reject(new Error("offline"))))));
    const box = screen.getByLabelText("Message");
    fireEvent.change(box, { target: { value: "first" } });
    fireEvent.keyDown(box, { key: "Enter" });
    expect(onSend).toHaveBeenCalled();
    fireEvent.change(box, { target: { value: "second thought" } });
    await act(async () => refuse());
    expect(box).toHaveValue("first\nsecond thought");
  });

  it("says Enter steers and the shortcut queues only while the Agent works in the thread", () => {
    renderComposer();
    expect(screen.queryByText(/steers the Agent/)).not.toBeInTheDocument();
    act(() => useAgentStreamStore.getState().setStream("c-1", { messageId: "m-1", text: "", streaming: true }));
    expect(screen.getByText(/steers the Agent/)).toHaveTextContent("Enter steers the Agent · Ctrl Enter queues");
  });

  it.each([{ isComposing: true }, { keyCode: 229 }])("keeps the message when Enter only accepts an input method's word (%o)", async (key) => {
    const { onSend } = renderComposer();
    const input = screen.getByLabelText("Message");
    await userEvent.type(input, "こんにちは");

    fireEvent.keyDown(input, { key: "Enter", ...key });
    expect(onSend).not.toHaveBeenCalled();
    fireEvent.keyDown(input, { key: "Enter" });
    await waitFor(() => expect(onSend).toHaveBeenCalledTimes(1));
  });

  it("does not send on Shift+Enter, and inserts a newline instead", async () => {
    const user = userEvent.setup();
    const { onSend } = renderComposer();
    const input = screen.getByLabelText("Message");
    await user.type(input, "line one{Shift>}{Enter}{/Shift}line two");
    expect(onSend).not.toHaveBeenCalled();
    expect(input).toHaveValue("line one\nline two");
  });

  it("does not send an empty or whitespace-only message", async () => {
    const user = userEvent.setup();
    const { onSend } = renderComposer();
    await user.type(screen.getByLabelText("Message"), "{Enter}");
    expect(onSend).not.toHaveBeenCalled();
    await user.type(screen.getByLabelText("Message"), "   ");
    await user.keyboard("{Enter}");
    expect(onSend).not.toHaveBeenCalled();
  });

  it("opens the @ mention picker with Agent plus workspace members, prefix-filtered while typing", async () => {
    const user = userEvent.setup();
    renderComposer();
    const input = screen.getByLabelText("Message");
    await user.type(input, "@o");
    expect(await screen.findByRole("option", { name: /@oscar/ })).toBeInTheDocument();
    expect(screen.getByRole("option", { name: /@olive/ })).toBeInTheDocument();
    expect(screen.queryByRole("option", { name: /@Agent/ })).not.toBeInTheDocument();

    await user.type(input, "sc");
    expect(screen.getByRole("option", { name: /@oscar/ })).toBeInTheDocument();
    expect(screen.queryByRole("option", { name: /@olive/ })).not.toBeInTheDocument();
  });

  it("lists the ticket's plays after @Agent in a ticket's thread, and picking one inserts its name", async () => {
    vi.mocked(api.get).mockImplementation(async (url: string) =>
      url.includes("/plays/applicable") ? { data: [{ id: "p1", label: "Fix it" }, { id: "p2", label: "Review it" }] } : { data: people },
    );
    const user = userEvent.setup();
    renderWithClient(<ChatComposer workspaceId="ws-1" conversationId="c-1" ticketProjectId="pr-1" onSend={vi.fn(async () => {})} />);
    const input = screen.getByLabelText("Message");
    await user.type(input, "@Agent f");
    expect(await screen.findByRole("option", { name: /Fix it/ })).toBeInTheDocument();
    expect(screen.queryByRole("option", { name: /Review it/ })).not.toBeInTheDocument();
    await user.keyboard("{Enter}");
    expect(input).toHaveValue("@Agent Fix it ");
    await user.type(input, "the login");
    expect(screen.queryByRole("listbox", { name: "Mention suggestions" })).not.toBeInTheDocument();
  });

  it("offers no plays after @Agent outside a ticket's thread", async () => {
    const user = userEvent.setup();
    renderComposer();
    await user.type(screen.getByLabelText("Message"), "@Agent f");
    expect(screen.queryByRole("listbox", { name: "Mention suggestions" })).not.toBeInTheDocument();
    expect(vi.mocked(api.get).mock.calls.some(([url]) => String(url).includes("/plays/applicable"))).toBe(false);
  });

  it("picks a mention with Enter, inserting the handle and closing the picker", async () => {
    const user = userEvent.setup();
    renderComposer();
    const input = screen.getByLabelText("Message");
    await user.type(input, "hey @osc");
    await screen.findByRole("option", { name: /@oscar/ });
    await user.keyboard("{Enter}");
    expect(input).toHaveValue("hey @oscar ");
    expect(screen.queryByRole("listbox", { name: "Mention suggestions" })).not.toBeInTheDocument();
  });

  it("lists a member by display name, not their email login, and still inserts the login on pick", async () => {
    const user = userEvent.setup();
    renderComposer();
    const input = screen.getByLabelText("Message");
    await user.type(input, "@Ali");
    expect(await screen.findByRole("option", { name: "@Alice" })).toBeInTheDocument();
    expect(screen.queryByText(/alice@example\.com/)).not.toBeInTheDocument();
    await user.keyboard("{Enter}");
    expect(input).toHaveValue("@alice@example.com ");
  });

  it("uploads a picked image against the conversation and sends a body with the markdown line", async () => {
    vi.mocked(api.post).mockResolvedValue({
      data: { id: "a-1", conversation_id: "c-1", name: "shot.png", content_type: "image/png", size: 3 },
    });
    const user = userEvent.setup();
    const { onSend } = renderComposer();

    await user.upload(screen.getByLabelText("Choose image files"), pngFile());

    await waitFor(() => expect(api.post).toHaveBeenCalled());
    const form = vi.mocked(api.post).mock.calls[0]?.[1] as FormData;
    expect(vi.mocked(api.post).mock.calls[0]?.[0]).toBe("/api/attachments");
    expect(form.get("conversation_id")).toBe("c-1");

    await screen.findByAltText("shot.png");
    await user.type(screen.getByLabelText("Message"), "{Enter}");
    await waitFor(() => expect(onSend).toHaveBeenCalledWith("![shot.png](/api/attachments/a-1)", false));
  });

  it("toasts and uploads nothing when a non-image file is pasted", async () => {
    renderComposer();
    const file = new File(["pdf"], "spec.pdf", { type: "application/pdf" });

    fireEvent.paste(screen.getByLabelText("Message"), {
      clipboardData: { files: [file], items: [], types: ["Files"], getData: () => "" },
    });

    await waitFor(() => expect(toast.error).toHaveBeenCalledWith("Only images can be attached"));
    expect(api.post).not.toHaveBeenCalled();
  });

  it("removes a pending attachment by deleting it and dropping its thumbnail", async () => {
    vi.mocked(api.post).mockResolvedValue({
      data: { id: "a-1", conversation_id: "c-1", name: "shot.png", content_type: "image/png", size: 3 },
    });
    const user = userEvent.setup();
    renderComposer();

    await user.upload(screen.getByLabelText("Choose image files"), pngFile());
    await screen.findByAltText("shot.png");

    await user.click(screen.getByRole("button", { name: "Remove shot.png" }));

    await waitFor(() => expect(api.delete).toHaveBeenCalledWith("/api/attachments/a-1"));
    expect(screen.queryByAltText("shot.png")).not.toBeInTheDocument();
  });

  it("does not send on Enter while an upload is in flight, then sends once it finishes", async () => {
    let resolveUpload: (value: { data: unknown }) => void = () => {};
    vi.mocked(api.post).mockReturnValue(
      new Promise((resolve) => {
        resolveUpload = resolve;
      }) as ReturnType<typeof api.post>,
    );
    const user = userEvent.setup();
    const { onSend } = renderComposer();
    const input = screen.getByLabelText("Message");

    await user.type(input, "look");
    await user.upload(screen.getByLabelText("Choose image files"), pngFile());
    await user.type(input, "{Enter}");
    expect(onSend).not.toHaveBeenCalled();

    resolveUpload({ data: { id: "a-1", conversation_id: "c-1", name: "shot.png", content_type: "image/png", size: 3 } });
    await screen.findByAltText("shot.png");
    await user.type(input, "{Enter}");
    await waitFor(() => expect(onSend).toHaveBeenCalledWith("look\n![shot.png](/api/attachments/a-1)", false));
  });

  it("sends an image-only message with no text", async () => {
    vi.mocked(api.post).mockResolvedValue({
      data: { id: "a-1", conversation_id: "c-1", name: "shot.png", content_type: "image/png", size: 3 },
    });
    const user = userEvent.setup();
    const { onSend } = renderComposer();

    await user.upload(screen.getByLabelText("Choose image files"), pngFile());
    await screen.findByAltText("shot.png");
    await user.type(screen.getByLabelText("Message"), "{Enter}");
    await waitFor(() => expect(onSend).toHaveBeenCalledWith("![shot.png](/api/attachments/a-1)", false));
  });
});
