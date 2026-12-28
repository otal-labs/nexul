import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { HistoryVersionList } from "@/components/history/HistoryVersionList";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import type { HistoryFieldChange, HistoryRetention, HistoryVersionSummary } from "@/models/History";

vi.mock("@/api/client", () => ({ api: { get: vi.fn() } }));

const version = (n: number, day: number, current = false): HistoryVersionSummary => ({
  version: n,
  created_at: `2026-10-0${day}T10:00:00Z`,
  name: "",
  editor_ids: ["u-1"],
  via: "",
  current,
});

const change: HistoryFieldChange = {
  id: "c-1",
  field: "status",
  from: "In progress",
  to: "Testing",
  created_at: "2026-10-02T12:00:00Z",
  actor: { user_id: "u-1" },
};

beforeEach(() => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  vi.mocked(api.get).mockResolvedValue({
    data: {
      people: [
        { user_id: "u-1", login: "alice", display_name: "Alice Moreau", avatar_url: "" },
        { user_id: "u-2", login: "bob", display_name: "Bob Tanaka", avatar_url: "" },
      ],
    },
  });
});

describe("HistoryVersionList", () => {
  it("shows a field change between the versions it happened among, as a line that cannot be picked", () => {
    const client = new QueryClient();
    render(
      <QueryClientProvider client={client}>
        <HistoryVersionList versions={[version(2, 3, true), version(1, 1)]} changes={[change]} selected={2} onSelect={vi.fn()} />
      </QueryClientProvider>,
    );

    const items = screen.getAllByRole("listitem");
    expect(items[1]).toHaveTextContent("Status");
    expect(items[1]).toHaveTextContent("Testing");
    expect(screen.getAllByRole("button")).toHaveLength(2);
    expect(screen.getByText("Testing").closest("[aria-disabled]")).toHaveAttribute("aria-disabled", "true");
  });

  it("names everyone who saved a version under its time, with what it came through", async () => {
    const versions = [
      { ...version(4, 4, true), editor_ids: ["u-1", "u-2"], via: "mcp" },
      version(3, 3),
      { ...version(2, 2), editor_ids: [], via: "Docs mirror" },
      { ...version(1, 1), editor_ids: [] },
    ];
    render(
      <QueryClientProvider client={new QueryClient()}>
        <HistoryVersionList versions={versions} selected={4} onSelect={vi.fn()} />
      </QueryClientProvider>,
    );

    expect(await screen.findByText("Alice Moreau, Bob Tanaka via an agent")).toBeInTheDocument();
    expect(screen.getByText("Alice Moreau")).toBeInTheDocument();
    expect(screen.getByText("via Docs mirror")).toBeInTheDocument();
    expect(screen.getByText("Saved automatically")).toBeInTheDocument();
  });

  it("says 'plus named ones' only where a version can be named: docs always, others only once one is kept", () => {
    const render_ = (props: { retention?: HistoryRetention; named?: boolean }) =>
      render(
        <QueryClientProvider client={new QueryClient()}>
          <HistoryVersionList
            versions={[version(2, 3, true), { ...version(1, 1), name: props.named ? "Q3 freeze" : "" }]}
            selected={2}
            {...(props.retention !== undefined && { retention: props.retention })}
            onSelect={vi.fn()}
          />
        </QueryClientProvider>,
      );

    const first = render_({});
    expect(screen.getByText("Only the last 10 versions are kept, plus named ones.")).toBeInTheDocument();
    first.unmount();
    const second = render_({ retention: "ten" });
    expect(screen.getByText("Only the last 10 versions are kept.")).toBeInTheDocument();
    second.unmount();
    const third = render_({ retention: "ten", named: true });
    expect(screen.getByText("Only the last 10 versions are kept, plus named ones.")).toBeInTheDocument();
    third.unmount();
    render_({ retention: "all" });
    expect(screen.getByText("Every merged version is kept.")).toBeInTheDocument();
    expect(screen.queryByText(/Only the last 10/)).not.toBeInTheDocument();
    expect(screen.getByTitle("Every merged version is kept.")).toHaveTextContent("2 versions");
  });
});
