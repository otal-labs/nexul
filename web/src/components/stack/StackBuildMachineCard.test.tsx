import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";

import { StackBuildMachineCard } from "@/components/stack/StackBuildMachineCard";
import { asOwner } from "@/test/viewer";
import { makeStack } from "@/test/makeStack";
import type { Stack } from "@/models/Stack";

const mocks = vi.hoisted(() => ({ get: vi.fn(), patch: vi.fn() }));

vi.mock("@/api/client", () => ({ api: { get: mocks.get, patch: mocks.patch }, errorMessage: (e: Error) => e.message }));

const renderCard = (stack: Stack) =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <StackBuildMachineCard stack={stack} />
    </QueryClientProvider>,
  );

beforeEach(() => {
  vi.clearAllMocks();
  const viewer = asOwner();
  mocks.get.mockImplementation((url: string) =>
    url === "/api/machines/deployable" ? Promise.resolve({ data: [{ id: "m-1", name: "small" }, { id: "m-2", name: "big" }] }) : viewer(url),
  );
  mocks.patch.mockImplementation((_url: string, body: unknown) => Promise.resolve({ data: body }));
});

it("offers the other machines the viewer may deploy to, and saves the one picked", async () => {
  const user = userEvent.setup();
  renderCard(makeStack({ id: "s-1", machine: "small" }));
  await user.click(screen.getByRole("combobox", { name: "Build machine" }));
  expect((await screen.findAllByRole("option")).map((o) => o.textContent)).toEqual(["small, where it runs", "big"]);
  await user.click(screen.getByRole("option", { name: "big" }));
  expect(mocks.patch.mock.calls[0]?.[1]).toMatchObject({ build_machine: "big" });
});

it("goes back to building where the stack runs", async () => {
  const user = userEvent.setup();
  renderCard(makeStack({ id: "s-1", machine: "small", build_machine: "hidden-one" }));
  const picker = screen.getByRole("combobox", { name: "Build machine" });
  expect(picker).toHaveTextContent("hidden-one");
  await user.click(picker);
  await user.click(await screen.findByRole("option", { name: "small, where it runs" }));
  expect(mocks.patch.mock.calls[0]?.[1]).toMatchObject({ build_machine: "" });
});
