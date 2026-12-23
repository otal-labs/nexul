import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { PRChip } from "@/components/ticket/PRChip";
import type { PRLink } from "@/models/Ticket";

const pr = (state: PRLink["state"]): PRLink => ({
  owner: "acme",
  repo: "app",
  number: 42,
  title: "Fix login",
  sha: "abc",
  state,
});

// The chip asks for the workspace's hosts only for a pull request on one; the cache answers as the server would.
const renderChip = (link: PRLink) => {
  const client = new QueryClient();
  client.setQueryData(["git-hosts", ""], [{ id: "h-1", key: "git.example.com:3000", kind: "gitea", address: "http://git.example.com:3000" }]);
  render(<PRChip pr={link} />, { wrapper: ({ children }) => <QueryClientProvider client={client}>{children}</QueryClientProvider> });
};

describe("PRChip", () => {
  it.each(["open", "merged", "closed"] as const)("names a %s pull request's state and links to it", (state) => {
    renderChip(pr(state));
    expect(screen.getByRole("link", { name: `#42 Fix login, ${state}` })).toHaveAttribute(
      "href",
      "https://github.com/acme/app/pull/42",
    );
  });

  it("links to the pull request on the git host it is on", () => {
    renderChip({ ...pr("open"), owner: "acme@git.example.com:3000" });
    expect(screen.getByRole("link")).toHaveAttribute("href", "http://git.example.com:3000/acme/app/pulls/42");
  });
});
