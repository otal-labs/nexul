import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { describe, expect, it } from "vitest";

import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";

// A dialog a plain button, a menu item or a popover's button opens, with no DialogTrigger.
const Openers = () => {
  const [open, setOpen] = useState(false);
  const [popover, setPopover] = useState(false);
  return (
    <>
      <button onClick={() => setOpen(true)}>Add job</button>
      <DropdownMenu>
        <DropdownMenuTrigger>Field actions</DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuItem onSelect={() => setOpen(true)}>Edit</DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <Popover open={popover} onOpenChange={setPopover}>
        <PopoverTrigger>Release actions</PopoverTrigger>
        <PopoverContent>
          <button
            onClick={() => {
              setPopover(false);
              setOpen(true);
            }}
          >
            Delete
          </button>
        </PopoverContent>
      </Popover>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent aria-describedby={undefined}>
          <DialogTitle>Form</DialogTitle>
        </DialogContent>
      </Dialog>
    </>
  );
};

describe("DialogContent", () => {
  it("gives its close X the 44px touch hit area", () => {
    render(
      <Dialog open>
        <DialogContent aria-describedby={undefined}>
          <DialogTitle>New automation</DialogTitle>
        </DialogContent>
      </Dialog>,
    );

    // eslint-disable-next-line no-restricted-syntax -- hit-area is the hook index.css draws the 44px touch area on; jsdom draws no ::after to measure.
    expect(screen.getByRole("button", { name: "Close" })).toHaveClass("hit-area");
  });

  it.each([
    ["a button", ["Add job"], "Add job"],
    ["a menu item", ["Field actions", "Edit"], "Field actions"],
    ["a popover's button", ["Release actions", "Delete"], "Release actions"],
  ])("hands focus back when closed after %s opened it", async (_, path, home) => {
    const user = userEvent.setup();
    render(<Openers />);
    for (const name of path) {
      const role = name === "Edit" ? "menuitem" : "button";
      (await screen.findByRole(role, { name })).focus();
      await user.keyboard("{Enter}");
    }
    await screen.findByRole("dialog", { name: "Form" });

    await user.keyboard("{Escape}");

    await waitFor(() => expect(screen.queryByRole("dialog", { name: "Form" })).not.toBeInTheDocument());
    await waitFor(() => expect(screen.getByRole("button", { name: home })).toHaveFocus());
  });
});
