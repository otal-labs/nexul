import { useDndContext, type DndContextProps, type DragEndEvent, type DragOverEvent, type DragStartEvent } from "@dnd-kit/core";
import { act, fireEvent, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { KanbanBoard, type Swimlane } from "@/components/board/KanbanBoard";
import { useBoardStore } from "@/stores/boardStore";
import type { BoardStatus } from "@/models/Status";
import type { Ticket, TicketStatus } from "@/models/Ticket";
import { renderWithClient, testClient } from "@/test/renderWithClient";
import { makeTicket } from "@/test/makeTicket";

// TicketCard fetches ticket types and label colors via TanStack Query hooks,
// so every render needs a QueryClient ancestor. Empty-array responses are
// enough here since this file asserts on drag/drop and layout, not badge
// colors (see TicketCard.test.tsx for that).
vi.mock("@/api/client", () => ({
  api: { get: vi.fn().mockResolvedValue({ data: [] }), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  errorMessage: vi.fn(),
}));

vi.mock("react-router", async () => {
  const actual = await vi.importActual<typeof import("react-router")>("react-router");
  return { ...actual, useNavigate: () => vi.fn() };
});

// Every card and column here is draggable, as for a viewer who can write tickets and projects, unless a test narrows it.
const viewer = vi.hoisted(() => ({ holds: new Set(["tickets:write", "projects:write"]) }));
vi.mock("@/hooks/useActionState", () => ({
  useActionState: ({ permission }: { permission: string }) => ({ state: viewer.holds.has(permission) ? "live" : "hidden" }),
}));

// jsdom never lays anything out, so drags are driven through the handlers the board hands to DndContext.
const dnd = vi.hoisted(() => ({ props: null as DndContextProps | null }));
vi.mock("@dnd-kit/core", async () => {
  const actual = await vi.importActual<typeof import("@dnd-kit/core")>("@dnd-kit/core");
  return {
    ...actual,
    DndContext: (props: DndContextProps) => {
      dnd.props = props;
      return (
        <actual.DndContext {...props}>
          {props.children}
          <DropTargets />
        </actual.DndContext>
      );
    },
  };
});

// The drop targets collision detection may pick, which dnd-kit limits to the enabled ones.
const DropTargets = () => {
  const { droppableContainers } = useDndContext();
  return (
    <ul aria-label="Drop targets">
      {droppableContainers.getEnabled().map((container) => (
        <li key={container.id}>{container.id}</li>
      ))}
    </ul>
  );
};

const dropTargets = () =>
  within(screen.getByRole("list", { name: "Drop targets" }))
    .queryAllByRole("listitem")
    .map((item) => item.textContent ?? "");

const ticket = (id: string, title: string, status: string, categoryId: string = ""): Ticket => makeTicket({
  id,
  project_id: "p-1",
  category_id: categoryId,
  title,
  status: status as TicketStatus,
  developer: "oscar",
});

const columns: BoardStatus[] = [
  { id: "open", name: "Open", position: 0, kind: "progress", icon: "", created_at: "", updated_at: "" },
  { id: "in_progress", name: "In progress", position: 1, kind: "progress", icon: "", created_at: "", updated_at: "" },
  { id: "done", name: "Done", position: 2, kind: "done", icon: "", created_at: "", updated_at: "" },
];

const lane = (key: string, label: string, categoryId: string | null, tickets: Ticket[]): Swimlane => ({
  key,
  label,
  categoryId,
  tickets,
});

const swimlanes = [
  lane("Sprint 1", "Sprint 1", "c-1", [ticket("t-1", "Fix login", "open", "c-1"), ticket("t-2", "Wire FTS", "done", "c-1")]),
];

beforeEach(() => {
  viewer.holds = new Set(["tickets:write", "projects:write"]);
  vi.mocked(api.get).mockReset();
  vi.mocked(api.get).mockResolvedValue({ data: [] });
  useBoardStore.setState({ doneOpen: true, sortByPriority: false });
});

describe("KanbanBoard", () => {
  // Each query observer arms its own stale timer on mount, so per-card subscriptions stall opening a big board.
  it("subscribes to the board's queries once, however many cards it shows", () => {
    const observersWith = (cards: number) => {
      const client = testClient();
      const tickets = Array.from({ length: cards }, (_, i) => ticket(`t-${i}`, `Ticket ${i}`, "open", "c-1"));
      const { unmount } = renderWithClient(
        <KanbanBoard
          projectId="p-1"
          maxWidth="100%"
          columns={columns}
          swimlanes={[lane("Sprint 1", "Sprint 1", "c-1", tickets)]}
          onDrop={() => {}}
          onReorderColumns={() => {}}
          onAddTicket={() => {}}
        />,
        client,
      );
      const observers = client.getQueryCache().getAll().reduce((sum, query) => sum + query.getObserversCount(), 0);
      unmount();
      return observers;
    };
    expect(observersWith(20)).toBe(observersWith(1));
  });

  it("draws the stage row and every lane on one grid template, so a header never drifts off its column", () => {
    renderWithClient(
      <KanbanBoard
        projectId="p-1"
        maxWidth="100%"
        columns={columns}
        swimlanes={swimlanes}
        onDrop={() => {}}
        onReorderColumns={() => {}}
        onAddTicket={() => {}}
      />,
    );
    const header = document.querySelector('[data-board-grid="stage-row"]') as HTMLElement;
    const lanes = [...document.querySelectorAll('[data-board-grid="lane"]')] as HTMLElement[];
    expect(header.style.gridTemplateColumns).not.toBe("");
    expect(lanes.length).toBeGreaterThan(0);
    for (const laneGrid of lanes) expect(laneGrid.style.gridTemplateColumns).toBe(header.style.gridTemplateColumns);
  });

  it("ignores an over change that arrives with the pointer still, so the ghost's own layout shift cannot flip it between two cells", () => {
    const twoLanes = [
      lane("Sprint 1", "Sprint 1", "c-1", [ticket("t-1", "Fix login", "open", "c-1")]),
      lane("Sprint 2", "Sprint 2", "c-2", [ticket("t-3", "Ship search", "open", "c-2")]),
    ];
    renderWithClient(
      <KanbanBoard
        projectId="p-1"
        maxWidth="100%"
        columns={columns}
        swimlanes={twoLanes}
        onDrop={() => {}}
        onReorderColumns={() => {}}
        onAddTicket={() => {}}
      />,
    );
    const active = { id: "t-1", data: { current: undefined }, rect: { current: { initial: null, translated: null } } };
    const overDone = (categoryId: string, delta: { x: number; y: number }) =>
      ({
        active,
        delta,
        collisions: null,
        activatorEvent: null,
        over: { id: `done-${categoryId}`, rect: null, disabled: false, data: { current: { type: "column", statusId: "done", categoryId, kind: "done" } } },
      }) as unknown as DragOverEvent;
    const doneIn = (laneLabel: string) => within(screen.getByRole("region", { name: `Done column in ${laneLabel}` }));

    act(() => dnd.props!.onDragStart!({ active } as unknown as DragStartEvent));
    act(() => dnd.props!.onDragOver!(overDone("c-1", { x: 40, y: 10 })));
    expect(doneIn("Sprint 1").getByText("Fix login")).toBeInTheDocument();

    act(() => dnd.props!.onDragOver!(overDone("c-2", { x: 40, y: 10 })));
    expect(doneIn("Sprint 1").getByText("Fix login")).toBeInTheDocument();
    expect(doneIn("Sprint 2").queryByText("Fix login")).not.toBeInTheDocument();

    act(() => dnd.props!.onDragOver!(overDone("c-2", { x: 40, y: 90 })));
    expect(doneIn("Sprint 2").getByText("Fix login")).toBeInTheDocument();
  });

  it("sorted by priority, a column lists its cards highest first, and a drop changes a card's column without reordering it", () => {
    const at = (t: Ticket, position: number, priority: Ticket["priority"]): Ticket => ({ ...t, position, ...(priority ? { priority } : {}) });
    const sorted = [
      lane("Sprint 1", "Sprint 1", "c-1", [
        at(ticket("t-low", "Polish copy", "open", "c-1"), 0, "low"),
        at(ticket("t-urgent", "Checkout down", "open", "c-1"), 1, "urgent"),
        at(ticket("t-none", "Ship search", "in_progress", "c-1"), 0, undefined),
      ]),
    ];
    useBoardStore.setState({ sortByPriority: true });
    const onDrop = vi.fn();
    renderWithClient(<KanbanBoard projectId="p-1" maxWidth="100%" columns={columns} swimlanes={sorted} onDrop={onDrop} onReorderColumns={() => {}} onAddTicket={() => {}} />);
    const open = screen.getByRole("region", { name: "Open column in Sprint 1" }).textContent ?? "";
    expect(open.indexOf("Checkout down")).toBeLessThan(open.indexOf("Polish copy"));

    const active = { id: "t-none", data: { current: undefined }, rect: { current: { initial: null, translated: null } } };
    act(() => dnd.props!.onDragStart!({ active } as unknown as DragStartEvent));
    act(() =>
      dnd.props!.onDragEnd!({
        active,
        over: { id: "t-low", rect: null, disabled: false, data: { current: { type: "card", ticketId: "t-low", statusId: "open", categoryId: "c-1" } } },
      } as unknown as DragEndEvent),
    );
    expect(onDrop).toHaveBeenCalledWith([{ kind: "status", ticketId: "t-none", status: "open" }]);
  });

  it("gives a card dropped into Done a place there only once Done's own cards are in", () => {
    const cards = (done: Ticket[]) => [lane("Sprint 1", "Sprint 1", "c-1", [ticket("t-1", "Fix login", "open", "c-1"), ...done])];
    const doneColumns = columns.map((column) => (column.id === "in_progress" ? { ...column, kind: "done" as const } : column));
    const dropsInto = (doneIn: boolean, done: Ticket[]) => {
      const onDrop = vi.fn();
      const { unmount } = renderWithClient(<KanbanBoard projectId="p-1" maxWidth="100%" columns={doneColumns} doneIn={doneIn} swimlanes={cards(done)} onDrop={onDrop} onReorderColumns={() => {}} onAddTicket={() => {}} />);
      const active = { id: "t-1", data: { current: undefined }, rect: { current: { initial: null, translated: null } } };
      act(() => dnd.props!.onDragStart!({ active } as unknown as DragStartEvent));
      act(() => dnd.props!.onDragEnd!({ active, over: { id: "cell", rect: null, disabled: false, data: { current: { type: "column", statusId: "in_progress", categoryId: "c-1" } } } } as unknown as DragEndEvent));
      unmount();
      return onDrop.mock.calls[0]?.[0];
    };
    const status = { kind: "status", ticketId: "t-1", status: "in_progress" };

    expect(dropsInto(false, [])).toEqual([status]);
    expect(dropsInto(true, [ticket("t-9", "Ship search", "in_progress", "c-1")])).toEqual([status, { kind: "reorder", ticketId: "t-1", order: ["t-9", "t-1"] }]);
  });

  it("keeps a dropped card in its new column while another is dragged, dropped and saved after it", async () => {
    const cards = [lane("Sprint 1", "Sprint 1", "c-1", [ticket("t-1", "Fix login", "open", "c-1"), ticket("t-2", "Ship search", "open", "c-1")])];
    const saves: (() => void)[] = [];
    const onDrop = vi.fn(() => new Promise<void>((saved) => saves.push(saved)));
    renderWithClient(<KanbanBoard projectId="p-1" maxWidth="100%" columns={columns} swimlanes={cards} onDrop={onDrop} onReorderColumns={() => {}} onAddTicket={() => {}} />);
    const inProgress = () => within(screen.getByRole("region", { name: "In progress column in Sprint 1" }));
    const active = (id: string) => ({ id, data: { current: undefined }, rect: { current: { initial: null, translated: null } } });
    const pickUp = (id: string) => act(() => dnd.props!.onDragStart!({ active: active(id) } as unknown as DragStartEvent));
    const drop = (id: string, statusId: string) =>
      act(() => dnd.props!.onDragEnd!({ active: active(id), over: { id: "cell", rect: null, disabled: false, data: { current: { type: "column", statusId, categoryId: "c-1" } } } } as unknown as DragEndEvent));

    pickUp("t-1");
    drop("t-1", "in_progress");
    pickUp("t-2");
    expect(inProgress().getByText("Fix login")).toBeInTheDocument();
    drop("t-2", "in_progress");
    await act(async () => saves[0]!());
    expect(inProgress().getByText("Fix login")).toBeInTheDocument();
    expect(inProgress().getByText("Ship search")).toBeInTheDocument();

    pickUp("t-2");
    drop("t-2", "open");
    expect(onDrop).toHaveBeenLastCalledWith(expect.arrayContaining([{ kind: "status", ticketId: "t-2", status: "open" }]));
  });

  it("renders the dragged card's overlay outside the page, so a blurred page frame cannot offset it from the pointer", async () => {
    const { container } = renderWithClient(
      <KanbanBoard projectId="p-1" maxWidth="100%" columns={columns} swimlanes={swimlanes} onDrop={() => {}} onReorderColumns={() => {}} onAddTicket={() => {}} />,
    );
    const card = within(container).getByText("Fix login").closest<HTMLElement>('[role="button"]')!;
    fireEvent.mouseDown(card, { button: 0, clientX: 0, clientY: 0 });
    fireEvent.mouseMove(document, { clientX: 20, clientY: 0 });

    const copies = await screen.findAllByText("Fix login");
    expect(copies.filter((copy) => !container.contains(copy))).toHaveLength(1);
    fireEvent.mouseUp(document);
  });

  it("picks a card up with Space, so a keyboard user can move it", async () => {
    const { container } = renderWithClient(
      <KanbanBoard projectId="p-1" maxWidth="100%" columns={columns} swimlanes={swimlanes} onDrop={() => {}} onReorderColumns={() => {}} onAddTicket={() => {}} />,
    );
    const card = within(container).getByText("Fix login").closest<HTMLElement>('[role="button"]')!;
    card.focus();
    fireEvent.keyDown(card, { code: "Space", key: " " });

    const copies = await screen.findAllByText("Fix login");
    expect(copies.filter((copy) => !container.contains(copy))).toHaveLength(1);
  });

  it("takes no drop in a collapsed lane, whose hidden columns still measure over the lane below", async () => {
    const twoLanes = [
      lane("Sprint 2", "Sprint 2", "c-2", [ticket("t-3", "Ship search", "open", "c-2")]),
      lane("Sprint 1", "Sprint 1", "c-1", [ticket("t-1", "Fix login", "open", "c-1")]),
    ];
    renderWithClient(<KanbanBoard projectId="p-1" maxWidth="100%" columns={columns} swimlanes={twoLanes} onDrop={() => {}} onReorderColumns={() => {}} onAddTicket={() => {}} />);
    await userEvent.click(within(screen.getByRole("region", { name: "Sprint 2 swimlane" })).getByRole("button", { expanded: true }));

    const targets = dropTargets();
    expect(targets.filter((id) => id.startsWith("column-Sprint 2-") || id === "t-3")).toEqual([]);
    expect(targets).toEqual(expect.arrayContaining(["column-Sprint 1-open", "column-Sprint 1-done", "t-1"]));
  });

  it("still takes a card in a column the viewer may not reorder", () => {
    viewer.holds = new Set(["tickets:write"]);
    renderWithClient(<KanbanBoard projectId="p-1" maxWidth="100%" columns={columns} swimlanes={swimlanes} onDrop={() => {}} onReorderColumns={() => {}} onAddTicket={() => {}} />);

    expect(screen.queryByRole("button", { name: "Reorder Done" })).not.toBeInTheDocument();
    expect(dropTargets()).toEqual(expect.arrayContaining(["column-Sprint 1-open", "column-Sprint 1-in_progress", "column-Sprint 1-done"]));
  });
});
