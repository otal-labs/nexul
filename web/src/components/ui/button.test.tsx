import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { Button } from "@/components/ui/button";
import { Popover, PopoverTrigger } from "@/components/ui/popover";

describe("Button loading", () => {
  it("keeps its label, shows a spinner, and swallows clicks while busy", async () => {
    const onClick = vi.fn();
    render(
      <Button loading onClick={onClick}>
        Save
      </Button>,
    );

    const button = screen.getByRole("button", { name: /save/i });
    expect(button).toBeDisabled();
    expect(button).toHaveAttribute("aria-busy", "true");
    expect(button.querySelector("[data-slot=spinner]")).toBeInTheDocument();
    await userEvent.setup().click(button);
    expect(onClick).not.toHaveBeenCalled();
  });
});

describe("Button touch area", () => {
  it("keeps its 44px touch area when a trigger wrapping it replaces its data-slot", () => {
    render(
      <Popover>
        <PopoverTrigger asChild>
          <Button size="icon" aria-label="Views" />
        </PopoverTrigger>
      </Popover>,
    );

    const button = screen.getByRole("button", { name: "Views" });
    expect(button).toHaveAttribute("data-slot", "popover-trigger");
    // eslint-disable-next-line no-restricted-syntax -- hit-area is the hook index.css draws the 44px touch area on; jsdom draws no ::after to measure.
    expect(button).toHaveClass("hit-area");
  });
});
