import { act, fireEvent, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactElement } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { DocCommentComposer } from "@/components/doc/comments/DocCommentComposer";
import { ProjectName } from "@/components/project/ProjectName";
import { CreateEmptyProject } from "@/components/settings/CreateEmptyProject";
import type { Project } from "@/models/Project";
import { asOwner } from "@/test/viewer";

vi.mock("@/hooks/useActionState", async () => (await import("@/test/liveActions")).liveActions);
vi.mock("@/api/client", () => ({ api: { get: vi.fn(), post: vi.fn() }, errorMessage: (e: Error) => e.message }));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const show = (ui: ReactElement) => render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{ui}</QueryClientProvider>);

// A request that settles when the test says so, so every repeat of the key lands while it is out.
const held = () => {
  let finish: (value: unknown) => void = () => {};
  const send = vi.fn(() => new Promise<unknown>((resolve) => (finish = resolve)));
  return { send, finish: (value?: unknown) => act(async () => finish(value)) };
};

const holdEnter = async (field: HTMLElement, keys: object = {}) => {
  for (const repeat of [false, true, true]) await act(async () => void fireEvent.keyDown(field, { key: "Enter", repeat, ...keys }));
};

describe("holding Enter", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(api.get).mockImplementation(asOwner() as never);
  });

  it("posts one doc comment, and the next one after it", async () => {
    const { send, finish } = held();
    show(<DocCommentComposer placeholder="Comment" pending={false} onSubmit={send} onCancel={vi.fn()} />);
    const box = screen.getByRole("textbox", { name: "Comment" });
    fireEvent.change(box, { target: { value: "Why this limit?" } });
    await holdEnter(box, { metaKey: true });
    expect(send).toHaveBeenCalledTimes(1);

    await finish();
    expect(box).toHaveValue("");
    fireEvent.change(box, { target: { value: "And this one?" } });
    await holdEnter(box, { metaKey: true });
    expect(send).toHaveBeenLastCalledWith("And this one?");
    expect(send).toHaveBeenCalledTimes(2);
  });

  it("makes one empty project", async () => {
    const { send, finish } = held();
    vi.mocked(api.post).mockImplementation(send as never);
    const onCreated = vi.fn();
    show(<CreateEmptyProject computerId="c-1" onCreated={onCreated} />);
    const name = screen.getByRole("textbox", { name: "Folder name" });
    fireEvent.change(name, { target: { value: "my-notes" } });
    await holdEnter(name);
    await finish({ data: { id: "hp-1", title: "my-notes", path: "/work/my-notes" } });
    expect(send).toHaveBeenCalledTimes(1);
    expect(onCreated).toHaveBeenCalledWith("hp-1");
  });

  it("renames a project once, the blur after it included", async () => {
    const { send, finish } = held();
    show(<ProjectName project={{ id: "p-1", name: "Acme", prefix: "ACM", workspace_id: "ws-1" } as Project} onRename={send} />);
    fireEvent.click(screen.getByRole("button", { name: "Rename project" }));
    const name = screen.getByRole("textbox", { name: "Project name" });
    fireEvent.change(name, { target: { value: "Acme Ltd" } });
    await holdEnter(name);
    await act(async () => void fireEvent.blur(name));
    await finish();
    expect(send).toHaveBeenCalledTimes(1);
  });
});
