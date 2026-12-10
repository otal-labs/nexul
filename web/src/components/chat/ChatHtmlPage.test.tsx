import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { describe, expect, it } from "vitest";

import { MessageBody } from "@/components/chat/MessageBody";

const body = "Sales by month:\n```html-page\n<h1>Q3</h1>\n```";

const renderBody = (pages: boolean) =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <MemoryRouter>
        <MessageBody body={body} mentionHandles={[]} pages={pages} />
      </MemoryRouter>
    </QueryClientProvider>,
  );

describe("ChatHtmlPage", () => {
  it("shows a stranger's page as its source with nothing to run", () => {
    renderBody(false);

    expect(screen.queryByRole("button", { name: "Run" })).toBeNull();
    expect(screen.getByText("<h1>Q3</h1>")).toBeInTheDocument();
  });

  it("runs a member's page only once the reader presses Run, on an opaque origin", async () => {
    renderBody(true);
    expect(screen.queryByTitle("HTML page")).toBeNull();

    await userEvent.click(screen.getByRole("button", { name: "Run" }));

    const frame = await screen.findByTitle<HTMLIFrameElement>("HTML page");
    expect(frame.getAttribute("sandbox")).toBe("allow-scripts");
    expect(frame.getAttribute("srcdoc")).toContain("<h1>Q3</h1>");
  });
});
