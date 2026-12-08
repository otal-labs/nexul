import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { ComposerComputerButton } from "@/components/chat/ComposerComputerButton";
import { useChatDraftStore } from "@/stores/chatDraftStore";
import { computer } from "@/test/agentComputers";

vi.mock("@/api/client", () => ({ api: { get: vi.fn() }, errorMessage: vi.fn(() => "error") }));

const serve = (computers: unknown[]) =>
  vi.mocked(api.get).mockImplementation(async (url: string) => ({
    data: { computers: url === "/api/pairing/presence" ? {} : computers },
  }));

const renderButton = () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
  return render(<ComposerComputerButton conversationId="conv-1" />, { wrapper });
};

const desk = computer({ id: "c-desk", name: "desk" });
const laptop = computer({ id: "c-laptop", name: "laptop", position: 1, runner: { connected: false, last_seen: "2026-10-10T12:00:00Z", reconnecting: false } });

beforeEach(() => {
  useChatDraftStore.setState({ agentComputers: {} });
  vi.mocked(api.get).mockReset();
});

describe("ComposerComputerButton", () => {
  it("shows nothing with only one computer to run on", async () => {
    serve([desk]);
    const { container } = renderButton();
    await vi.waitFor(() => expect(api.get).toHaveBeenCalled());
    expect(container).toBeEmptyDOMElement();
  });

  it("pins this conversation's @Agent turns to the computer picked, and back to the run order", async () => {
    const user = userEvent.setup();
    serve([desk, laptop]);
    renderButton();

    await user.click(await screen.findByRole("button", { name: "@Agent runs on your run order" }));
    await user.click(screen.getByRole("menuitemradio", { name: /laptop/ }));
    expect(useChatDraftStore.getState().agentComputers).toEqual({ "conv-1": "c-laptop" });
    expect(screen.getByRole("button", { name: "@Agent runs on laptop" })).toHaveTextContent("laptop");

    await user.click(screen.getByRole("button", { name: "@Agent runs on laptop" }));
    await user.click(screen.getByRole("menuitemradio", { name: /Run order/ }));
    expect(useChatDraftStore.getState().agentComputers).toEqual({});
  });

  it("reads a pick of a computer that left the list as the run order", async () => {
    useChatDraftStore.setState({ agentComputers: { "conv-1": "c-gone" } });
    serve([desk, laptop]);
    renderButton();

    expect(await screen.findByRole("button", { name: "@Agent runs on your run order" })).toBeInTheDocument();
  });
});
