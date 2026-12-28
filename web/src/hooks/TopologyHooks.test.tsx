import { act, renderHook, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { MemoryRouter } from "react-router";
import { toast } from "sonner";

import { finishTopologySaves, topologyFollower, useAddTopologyNode, useFetchTopology, useRemoveTopologyNode, useSaveTopology } from "@/hooks/TopologyHooks";
import type { Canvas } from "@/models/Topology";
import { useFlowStore } from "@/stores/flowStore";
import { useSessionStore } from "@/stores/sessionStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { followFrame } from "@/test/followFrame";
import { renderWithClient } from "@/test/renderWithClient";

const mocks = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), post: vi.fn(), delete: vi.fn() }));

vi.mock("@/api/client", () => ({ api: mocks, errorMessage: () => "" }));
vi.mock("sonner", () => ({ toast: { error: vi.fn() } }));

const canvas = {
  schema_version: 2,
  nodes: [
    {
      id: "svc-api",
      type: "service",
      position: { x: 0, y: 0 },
      data: { service_id: "svc-api", name: "API", runtime: "docker", status: "healthy" },
    },
  ],
  edges: [],
};

const Harness = () => {
  const query = useFetchTopology();
  const nodeCount = useFlowStore((s) => s.nodes.length);
  return (
    <div>
      <span data-testid="status">{query.isPending ? "loading" : query.isSuccess ? "loaded" : "error"}</span>
      <span data-testid="nodes">{nodeCount}</span>
    </div>
  );
};

describe("useFetchTopology", () => {
  beforeEach(() => {
    mocks.get.mockReset();
    useFlowStore.setState({ nodes: [], edges: [], selectedNodeId: null });
    useWorkspaceStore.getState().selectWorkspace("ws-1", "acme");
  });

  it("fetches the canvas and applies it to the flow store", async () => {
    mocks.get.mockResolvedValue({ data: canvas });
    renderWithClient(
      <MemoryRouter>
        <Harness />
      </MemoryRouter>,
      new QueryClient(),
    );
    await screen.findByText("loaded");
    expect(mocks.get).toHaveBeenCalledWith("/api/topology", { params: { workspace: "ws-1" } });
    await vi.waitFor(() => {
      expect(screen.getByTestId("nodes").textContent).toBe("1");
    });
  });
});

describe("useFetchTopology across workspaces", () => {
  beforeEach(() => {
    mocks.get.mockReset();
    useWorkspaceStore.getState().selectWorkspace("ws-2", "other");
    useFlowStore.setState({ workspaceId: "ws-1", nodes: canvas.nodes as never, edges: [], selectedNodeId: null });
  });

  it("stays pending until the store holds the selected workspace's canvas, never the previous one's", async () => {
    mocks.get.mockResolvedValue({ data: { schema_version: 2, nodes: [], edges: [] } });
    renderWithClient(
      <MemoryRouter>
        <Harness />
      </MemoryRouter>,
      new QueryClient(),
    );
    expect(screen.getByTestId("status").textContent).toBe("loading");
    await screen.findByText("loaded");
    expect(mocks.get).toHaveBeenCalledWith("/api/topology", { params: { workspace: "ws-2" } });
    expect(useFlowStore.getState().workspaceId).toBe("ws-2");
    expect(screen.getByTestId("nodes").textContent).toBe("0");
  });
});

interface Request {
  method: "get" | "put" | "post" | "delete";
  workspace: string;
  // The server has it, and its answer is still on the way.
  land: () => void;
  answer: () => void;
  fail: () => void;
}

const card = (id: string, x = 1) => ({ id, type: "external" as const, position: { x, y: 1 }, data: { name: id, label: "other" as const } });
const stored = (...ids: string[]): Canvas => ({ schema_version: 2, nodes: ids.map((id) => card(id)), edges: [] });
const cards = (canvas: { nodes: { id: string }[] } | undefined) => canvas?.nodes.map((n) => n.id).sort();
const lines = (canvas: { edges: { id: string }[] } | undefined) => canvas?.edges.map((e) => e.id).sort();

describe("drawing while requests are out", () => {
  let server: Record<string, Canvas>;
  let out: Request[];
  let client: QueryClient;
  let page: ReturnType<typeof open>;

  const respond = (method: Request["method"], change: (canvas: Canvas, arg: never) => Canvas) => (url: string, a: unknown, b: unknown) => {
    const bodyless = method === "get" || method === "delete";
    const { workspace } = ((bodyless ? a : b) as { params: { workspace: string } }).params;
    const arg = bodyless ? url.split("/").pop() : structuredClone(a);
    return new Promise((resolve, reject) => {
      let answer: Canvas | undefined;
      const land = () => {
        server[workspace] = answer ? server[workspace]! : change(server[workspace]!, arg as never);
        answer ??= structuredClone(server[workspace]);
      };
      out.push({ method, workspace, land, answer: () => (land(), resolve({ data: answer })), fail: () => reject(new Error("timed out")) });
    });
  };
  const open = () => {
    const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    return renderHook(() => ({ canvas: useFetchTopology(), save: useSaveTopology(), add: useAddTopologyNode(), remove: useRemoveTopologyNode() }), { wrapper });
  };
  // Counted in turns, not milliseconds, so a busy machine changes nothing.
  const settle = () =>
    act(async () => {
      for (let turn = 0; turn < 10; turn++) await new Promise((resolve) => setTimeout(resolve, 0));
    });
  const next = async (step: "answer" | "fail" = "answer") => {
    out.shift()![step]();
    await settle();
  };
  const answerAll = async () => {
    while (out.length) await next();
  };
  const frame = async (workspace = "ws-1") => {
    await act(async () => void followFrame(topologyFollower, "topology", { workspace_id: workspace }, client));
    await settle();
  };
  const show = () => useFlowStore.getState();
  const draw = async (id: string) => {
    act(() => show().setEdges([...show().edges, { id, source: "a", target: "b", type: "relation", data: { kind: "depends_on" } }]));
    page.result.current.save.mutate();
    await settle();
  };
  const saved = () => mocks.put.mock.calls.map(([, body]) => lines(body as Canvas));

  beforeEach(async () => {
    server = { "ws-1": stored("a", "b", "x"), "ws-2": stored("z") };
    out = [];
    mocks.get.mockReset().mockImplementation(respond("get", (canvas) => canvas));
    mocks.put.mockReset().mockImplementation(respond("put", (_, body: Canvas) => body));
    mocks.post.mockReset().mockImplementation(respond("post", (canvas, node: Canvas["nodes"][number]) => ({ ...canvas, nodes: [...canvas.nodes, node] })));
    mocks.delete.mockReset().mockImplementation(respond("delete", (canvas, id: string) => ({ ...canvas, nodes: canvas.nodes.filter((n) => n.id !== id) })));
    useWorkspaceStore.getState().selectWorkspace("ws-1", "acme");
    useFlowStore.setState(useFlowStore.getInitialState());
    client = new QueryClient({ defaultOptions: { queries: { staleTime: 30_000, retry: false } } });
    page = open();
    await settle();
    await next();
  });
  // A request left out would hold the next test's workspace.
  afterEach(answerAll);

  it("saves one at a time, and the next save takes everything drawn meanwhile", async () => {
    await draw("1");
    await draw("2");
    await draw("3");
    expect(saved()).toEqual([["1"]]);
    await answerAll();
    expect(saved()).toEqual([["1"], ["1", "2", "3"]]);
    expect(lines(show())).toEqual(["1", "2", "3"]);
  });

  it("keeps a card removed and a card added while a save waits", async () => {
    await draw("1");
    await draw("2");
    page.result.current.remove.mutate("x");
    page.result.current.add.mutate(card("new"));
    await settle();
    await answerAll();
    expect([cards(server["ws-1"]), cards(show())]).toEqual([["a", "b", "new"], ["a", "b", "new"]]);
    expect(lines(server["ws-1"])).toEqual(["1", "2"]);
  });

  it("leaves a line off that was removed while the save holding it was out", async () => {
    await draw("1");
    act(() => show().setEdges([]));
    await next();
    expect(lines(show())).toEqual([]);
  });

  it("shows somebody else's card beside an unsaved line, and saves both", async () => {
    await draw("1");
    await draw("2");
    out[0]!.land();
    server["ws-1"]!.nodes.push(card("theirs"));
    await frame();
    await answerAll();
    expect(cards(server["ws-1"])).toContain("theirs");
    expect([cards(show()), lines(show())]).toEqual([["a", "b", "theirs", "x"], ["1", "2"]]);
  });

  it("shows somebody else's card after a save failed, and keeps the line for the next save", async () => {
    await draw("1");
    server["ws-1"]!.nodes.push(card("theirs"));
    await frame();
    await next("fail");
    await answerAll();
    expect(cards(show())).toContain("theirs");
    await draw("2");
    await answerAll();
    expect([cards(server["ws-1"]), lines(server["ws-1"])]).toEqual([["a", "b", "theirs", "x"], ["1", "2"]]);
  });

  it("has the line when the page is opened again, before and after its save is answered", async () => {
    await draw("1");
    page.unmount();
    page = open();
    await settle();
    expect(lines(show())).toEqual(["1"]);
    page.unmount();
    await next();
    useFlowStore.setState(useFlowStore.getInitialState());
    page = open();
    await settle();
    expect(lines(show())).toEqual(["1"]);
  });

  it("saves a workspace that was left with its own canvas, and doesn't hold up the one switched to", async () => {
    await draw("1");
    await draw("2");
    act(() => useWorkspaceStore.getState().selectWorkspace("ws-2", "other"));
    await settle();
    expect(out.map((r) => [r.method, r.workspace])).toEqual([["put", "ws-1"], ["get", "ws-2"]]);
    out.splice(1, 1)[0]!.answer();
    await settle();
    act(() => useWorkspaceStore.getState().selectWorkspace("ws-1", "acme"));
    await settle();
    expect(lines(show())).toEqual(["1", "2"]);
    act(() => useWorkspaceStore.getState().selectWorkspace("ws-2", "other"));
    await answerAll();
    expect([cards(server["ws-1"]), lines(server["ws-1"])]).toEqual([["a", "b", "x"], ["1", "2"]]);
    expect([show().workspaceId, cards(show())]).toEqual(["ws-2", ["z"]]);

    act(() => useWorkspaceStore.getState().selectWorkspace("ws-1", "acme"));
    await settle();
    expect(lines(show())).toEqual(["1", "2"]);
  });

  it("saves somebody else's card that a read brought in while the save waited", async () => {
    server["ws-1"]!.nodes.push(card("theirs"));
    await frame();
    await draw("1");
    await answerAll();
    expect([cards(server["ws-1"]), lines(server["ws-1"])]).toEqual([["a", "b", "theirs", "x"], ["1"]]);
  });

  it("doesn't bring back a card somebody else removed, that a read left out while the save waited", async () => {
    server["ws-1"]!.nodes = server["ws-1"]!.nodes.filter((n) => n.id !== "x");
    await frame();
    await draw("1");
    await answerAll();
    expect([cards(server["ws-1"]), cards(show())]).toEqual([["a", "b"], ["a", "b"]]);
  });

  it("leaves off a line whose card is gone, which the server would refuse with every save from then on", async () => {
    page.result.current.remove.mutate("b");
    await settle();
    await draw("1");
    await answerAll();
    const sent = mocks.put.mock.calls.at(-1)![1] as Canvas;
    expect([cards(sent), lines(sent), lines(show())]).toEqual([["a", "x"], [], []]);
  });

  it("sends a save that still waits when the tab closes", async () => {
    await draw("1");
    await draw("2");
    window.dispatchEvent(new Event("pagehide"));
    expect(mocks.put).toHaveBeenLastCalledWith("/api/topology", expect.anything(), { params: { workspace: "ws-1" }, adapter: "fetch", fetchOptions: { keepalive: true } });
    expect(saved()).toEqual([["1"], ["1", "2"]]);
  });

  it("reads before saving again when the page left with a waiting save and came back", async () => {
    await draw("1");
    await draw("2");
    out[0]!.land();
    window.dispatchEvent(new Event("pagehide"));
    await settle();
    out.pop()!.answer();
    server["ws-1"]!.nodes.push(card("theirs"));
    await answerAll();
    expect([cards(server["ws-1"]), lines(server["ws-1"])]).toEqual([["a", "b", "theirs", "x"], ["1", "2"]]);
  });

  it("drops what the last sign-in drew and still waits, and ignores the answer that comes late", async () => {
    await draw("1");
    await draw("2");
    act(() => useSessionStore.getState().login("tok-bob"));
    client.clear();
    await next();
    expect(client.getQueryData(["getTopology", "ws-1"])).toBeUndefined();
    expect([show().workspaceId, show().edges]).toEqual(["", []]);
    await answerAll();
    expect(saved()).toEqual([["1"]]);
    expect(toast.error).not.toHaveBeenCalled();
  });

  it("waits for the saves before a sign-out, and no longer than its limit when one hangs", async () => {
    await draw("1");
    vi.useFakeTimers();
    const done = vi.fn();
    void finishTopologySaves().then(done);
    await vi.advanceTimersByTimeAsync(2_900);
    expect(done).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(200);
    expect(done).toHaveBeenCalled();
    vi.useRealTimers();
  });

  it("reads the canvas again once for a burst of frames, and not for another workspace's", async () => {
    mocks.get.mockClear();
    await frame("ws-2");
    expect(mocks.get).not.toHaveBeenCalled();
    await draw("1");
    await frame();
    await frame();
    await answerAll();
    expect(mocks.get).toHaveBeenCalledExactlyOnceWith("/api/topology", { params: { workspace: "ws-1" } });
  });
});
