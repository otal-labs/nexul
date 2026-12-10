import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { MessageBody } from "@/components/chat/MessageBody";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn() },
  errorMessage: vi.fn(() => "failed"),
}));

const renderBody = (body: string) =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <MessageBody body={body} mentionHandles={[]} />
    </QueryClientProvider>,
  );

describe("a trace zip in a message", () => {
  it("reads its steps only when opened, and shows the error a step ended in", async () => {
    vi.mocked(api.get).mockResolvedValue({
      data: { steps: [{ title: "Frame.click #save" }, { title: "Frame.click #missing", error: "Timeout 300ms exceeded." }], failed: 1 },
    });
    renderBody("## Trace\n[trace.zip](/api/attachments/a-1)");
    expect(screen.getByTitle("Download trace.zip")).toBeInTheDocument();
    expect(api.get).not.toHaveBeenCalled();

    await userEvent.setup().click(screen.getByRole("button", { name: "Steps" }));

    expect(await screen.findByText("Timeout 300ms exceeded.")).toBeInTheDocument();
    expect(screen.getByText("Frame.click #save")).toBeInTheDocument();
    expect(api.get).toHaveBeenCalledWith("/api/attachments/a-1/trace");
  });

  it("leaves any other file a plain download", () => {
    renderBody("[notes.txt](/api/attachments/a-2)");
    expect(screen.getByTitle("Download notes.txt")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Steps" })).not.toBeInTheDocument();
  });
});
