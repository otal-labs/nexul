import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { ColorSwatchButton } from "@/components/settings/ColorSwatchButton";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { renderWithClient } from "@/test/renderWithClient";
import { withOwner } from "@/test/viewer";

vi.mock("@/api/client", () => ({ api: { get: vi.fn() }, errorMessage: vi.fn() }));

beforeEach(() => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  vi.mocked(api.get).mockImplementation(withOwner(() => Promise.resolve({ data: [] })));
});

it("leaves alone a color someone else saved while the panel was open", async () => {
  const onChange = vi.fn();
  const swatch = (value: string) => <ColorSwatchButton permission="projects:write" projectId="p-1" label="Color for bug" value={value} onChange={onChange} />;
  const user = userEvent.setup();
  const { rerender } = renderWithClient(swatch("cyan"));

  await user.click(await screen.findByRole("button", { name: "Color for bug" }));
  rerender(swatch("lime"));
  await user.keyboard("{Escape}");

  expect(onChange).not.toHaveBeenCalled();
});
