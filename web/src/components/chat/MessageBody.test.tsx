import { QueryClient } from "@tanstack/react-query";
import { fireEvent, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router";
import { beforeAll, beforeEach, describe, expect, it } from "vitest";

import type { Conversation } from "@nexul/client-core/chat";

import { MessageBody } from "@/components/chat/MessageBody";
import { getChatConversationsKey } from "@/hooks/ChatHooks";
import { loadRichtext } from "@/hooks/useRichtext";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { renderWithClient } from "@/test/renderWithClient";

const channel: Conversation = {
  id: "c-ops",
  workspace_id: "ws-1",
  kind: "channel",
  name: "ops",
  created_by: "u1",
  created_at: "2026-10-01T00:00:00Z",
  updated_at: "2026-10-01T00:00:00Z",
};

const renderBody = (body: string, seed?: (client: QueryClient) => void, plain = false) => {
  const client = new QueryClient();
  seed?.(client);
  return renderWithClient(
    <MemoryRouter initialEntries={["/acme/chat/c-general"]}>
      <Routes>
        <Route path="/acme/chat/c-general" element={<MessageBody body={body} mentionHandles={["lena"]} plain={plain} />} />
        <Route path="/acme/chat/c-ops" element={<p>ops channel page</p>} />
      </Routes>
    </MemoryRouter>,
    client,
  );
};

// Browsers fire copy at the selection's element; user-event fires it at the focused one, so dispatch it directly.
const copied = (element: Element): string | undefined => {
  window.getSelection()?.selectAllChildren(element);
  const clipboard = new Map<string, string>();
  fireEvent.copy(element, { clipboardData: { setData: (type: string, value: string) => clipboard.set(type, value) } });
  return clipboard.get("text/plain");
};

beforeAll(() => loadRichtext());

beforeEach(() => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1", selectedWorkspaceSlug: "acme" });
});

describe("MessageBody links", () => {
  it("opens an external URL in a new tab without handing it the opener", () => {
    renderBody("docs at https://example.com/guide.");
    const link = screen.getByRole("link", { name: "https://example.com/guide" });
    expect(link).toHaveAttribute("href", "https://example.com/guide");
    expect(link).toHaveAttribute("target", "_blank");
    expect(link.getAttribute("rel")).toContain("noopener");
  });

  it("renders a same-origin chat URL as a pill named after the cached channel that navigates in-app", async () => {
    const url = `${window.location.origin}/acme/chat/c-ops`;
    renderBody(`@lena join ${url}`, (client) => client.setQueryData([getChatConversationsKey, "ws-1"], [channel]));
    expect(screen.getByText("@lena")).toBeInTheDocument();
    const pill = screen.getByRole("link", { name: "#ops" });
    expect((pill as HTMLAnchorElement).href).toBe(url);
    expect(pill).toHaveAttribute("title", url);
    expect(pill).not.toHaveAttribute("target");

    await userEvent.setup().click(pill);
    expect(await screen.findByText("ops channel page")).toBeInTheDocument();
  });

  it("falls back to the kind's label when the conversation is not cached", () => {
    renderBody(`${window.location.origin}/acme/chat/c-unknown`);
    expect(screen.getByRole("link", { name: "Chat" })).toBeInTheDocument();
  });

  it("copies a pill as its full URL rather than its label", () => {
    const url = `${window.location.origin}/acme/chat/c-ops`;
    renderBody(`join ${url} now`, (client) => client.setQueryData([getChatConversationsKey, "ws-1"], [channel]));
    expect(copied(screen.getByText(/join/).closest("p")!)).toBe(`join ${url} now`);
  });

  it("copies a selection over several blocks with a line for each", () => {
    const url = `${window.location.origin}/acme/chat/c-ops`;
    const { container } = renderBody(`see:\n\n- one\n  - ${url}\n- two\n\n| a | b |\n| - | - |\n| c | d |\n\nbye`);
    expect(copied(container.querySelector("div[class*=space-y]")!)).toBe(`see:\n\none\n${url}\ntwo\n\na\tb\nc\td\n\nbye`);
  });
});

describe("MessageBody markdown", () => {
  it("renders headings, emphasis, code, lists and quotes instead of their marks", () => {
    const { container } = renderBody("### Plan\n\n**Bold**, `code` and ~~old~~\n- one\n  - deeper\n- [x] shipped\n\n3. third\n\n> A quote");
    expect(screen.getByRole("heading", { name: "Plan" })).toBeInTheDocument();
    expect(screen.getByText("Bold").tagName).toBe("STRONG");
    expect(screen.getByText("code").tagName).toBe("CODE");
    expect(screen.getByText("deeper").closest("ul")?.parentElement?.tagName).toBe("LI");
    expect(screen.getByRole("img", { name: "Done" }).closest("li")).toHaveTextContent("shipped");
    expect(screen.getByText("third").closest("ol")).toHaveAttribute("start", "3");
    expect(screen.getByText("A quote").closest("blockquote")).not.toBeNull();
    expect(container).not.toHaveTextContent(/[#*`~>]/);
  });

  it("renders a table with markdown in its cells", () => {
    renderBody("| Step | Owner |\n| - | - |\n| Build | @lena |");
    expect(screen.getByRole("columnheader", { name: "Step" })).toBeInTheDocument();
    expect(screen.getByText("@lena").closest("td")?.firstElementChild?.tagName).toBe("STRONG");
  });

  it("keeps a single line break, a mention and a time code inside formatted text", () => {
    const { container } = renderBody("**hi @lena**\nat <t:1700000000:R>\nbye");
    expect(container.querySelector("p")?.textContent).toMatch(/^hi @lena\nat .+ ago\nbye$/);
    expect(screen.getByRole("button", { name: /ago/ })).toBeInTheDocument();
  });

  it("shows raw HTML and a definition line as typed", () => {
    const { container } = renderBody("<img src=x onerror=alert(1)> List<String>\n\n[todo]: milk");
    expect(container).toHaveTextContent("<img src=x onerror=alert(1)> List<String>");
    expect(container).toHaveTextContent("[todo]: milk");
    expect(container.querySelector("img")).toBeNull();
  });

  it("offers a remote image as a link and never loads it", () => {
    const { container } = renderBody("look ![a chart](https://example.com/c.png)");
    expect(screen.getByRole("link", { name: "Show image from example.com" })).toHaveAttribute("href", "https://example.com/c.png");
    expect(container.querySelector("img")).toBeNull();
  });

  it("titles a labelled link with its target and refuses a script one", () => {
    renderBody("[guide](https://example.com/g) [bad](javascript:alert(1)) [ERF-7](/tickets/ERF-7)");
    expect(screen.getByRole("link", { name: "guide" })).toHaveAttribute("title", "https://example.com/g");
    expect(screen.getByRole("link", { name: "ERF-7" })).toHaveAttribute("href", "/tickets/ERF-7");
    expect(screen.getAllByRole("link")).toHaveLength(2);
    expect(screen.getByText(/\[bad\]\(javascript:alert\(1\)\)/)).toBeInTheDocument();
  });

  it("leaves a plain body as typed, so mail cannot hide where a link leads", () => {
    const { container } = renderBody("**Your bank** [log in](https://example.com/x)", undefined, true);
    expect(container).toHaveTextContent("**Your bank** [log in](https://example.com/x)");
  });

  it.each([
    ["too long", "**a** ".repeat(4000)],
    ["nested too deep", `${">".repeat(500)} a`],
    ["nested past the parser's stack", ">".repeat(19_000)],
  ])("shows a text %s as typed", (_, body) => {
    const { container } = renderBody(body);
    expect(container.querySelector("p")?.textContent).toBe(body);
    expect(container.querySelector("strong, blockquote")).toBeNull();
  });
});
