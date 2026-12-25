import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ContextAwareConfirmation } from "react-confirm";
import { Link, RouterProvider, createMemoryRouter } from "react-router";
import { describe, expect, it } from "vitest";

import { OfflineLeaveGuard } from "@/components/doc/collab/OfflineLeaveGuard";
import type { RelayCollabProvider } from "@/lib/collab/provider";
import { renderWithClient } from "@/test/renderWithClient";

const visit = (provider: { unsaved: boolean }) => {
  const doc = (
    <>
      <OfflineLeaveGuard provider={provider as RelayCollabProvider} />
      <Link to="/board">Board</Link>
    </>
  );
  const router = createMemoryRouter([{ path: "/doc", element: doc }, { path: "/board", element: <p>the board</p> }], { initialEntries: ["/doc"] });
  return renderWithClient(
    <>
      <ContextAwareConfirmation.ConfirmationRoot />
      <RouterProvider router={router} />
    </>,
  );
};

describe("leaving a doc while offline", () => {
  it("asks about words typed since the connection went, and lets a reader go", async () => {
    const user = userEvent.setup();
    const provider = { unsaved: false };
    visit(provider);
    provider.unsaved = true;
    await user.click(screen.getByRole("link", { name: "Board" }));
    expect(await screen.findByText(/isn't saved yet/)).toBeInTheDocument();
    expect(screen.queryByText("the board")).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Discard changes" }));
    await waitFor(() => expect(screen.getByText("the board")).toBeInTheDocument());
  });
});
