import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useState, type ComponentProps } from "react";
import { describe, expect, it, vi } from "vitest";

import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";

// The dialog's scroll lock cancels scrolling outside its box, where the popover's portal is; Radix has let the layers
// opened from a dialog through since 1.9, so this fails if an upgrade takes that away.
describe("Popover inside a dialog", () => {
  it("lets the mouse wheel scroll its list", async () => {
    const tree = (open: boolean) => (
      <Dialog open>
        <DialogContent aria-describedby={undefined}>
          <DialogTitle>Report a bug</DialogTitle>
          <Popover open={open}>
            <PopoverTrigger>Found in…</PopoverTrigger>
            <PopoverContent>
              <div data-testid="list" style={{ overflowY: "auto" }}>
                <button type="button">NEXUL-1</button>
              </div>
            </PopoverContent>
          </Popover>
        </DialogContent>
      </Dialog>
    );
    // The popover opens after the dialog, as a click does: one open from the start is hidden with the rest of the page.
    const { rerender } = render(tree(false));
    rerender(tree(true));
    const list = screen.getByTestId("list");
    Object.defineProperty(list, "scrollHeight", { value: 600 });
    Object.defineProperty(list, "clientHeight", { value: 200 });

    const wheel = fireEvent.wheel(await screen.findByRole("button", { name: "NEXUL-1" }), { deltaY: 100 });

    expect(wheel).toBe(true);
  });
});

describe("Popover on a control that needs a right", () => {
  const Gated = ({ allowed, ...props }: ComponentProps<"button"> & { allowed: boolean }) => (allowed ? <button type="button" {...props} /> : <span>Status</span>);
  const list = (allowed: boolean) => (
    <>
      <PopoverTrigger asChild>
        <Gated allowed={allowed}>Status</Gated>
      </PopoverTrigger>
      <PopoverContent>Done</PopoverContent>
    </>
  );

  it("closes once its person loses the right, and stays closed when it comes back", async () => {
    const { rerender } = render(<Popover>{list(true)}</Popover>);
    fireEvent.click(screen.getByRole("button", { name: "Status" }));
    expect(await screen.findByText("Done")).toBeInTheDocument();

    rerender(<Popover>{list(true)}</Popover>);
    await act(async () => {});
    expect(screen.getByText("Done")).toBeInTheDocument();

    rerender(<Popover>{list(false)}</Popover>);
    await waitFor(() => expect(screen.queryByText("Done")).not.toBeInTheDocument());
    rerender(<Popover>{list(true)}</Popover>);
    await act(async () => {});
    expect(screen.queryByText("Done")).not.toBeInTheDocument();
  });

  it("tells the parent that holds it open, but not when the whole page goes", async () => {
    const told = vi.fn();
    const Row = ({ allowed }: { allowed: boolean }) => {
      const [open, setOpen] = useState(true);
      return (
        <Popover open={open} onOpenChange={(next) => { told(next); setOpen(next); }}>
          {list(allowed)}
        </Popover>
      );
    };
    const first = render(<Row allowed />);
    first.unmount();
    await act(async () => {});
    expect(told).not.toHaveBeenCalled();

    const { rerender } = render(<Row allowed />);
    rerender(<Row allowed={false} />);
    await waitFor(() => expect(told).toHaveBeenCalledWith(false));
  });
});
