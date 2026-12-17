import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";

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
});
