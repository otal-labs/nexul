import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";

import { SeenByCell } from "@/components/accessgrid/SeenByCell";

describe("SeenByCell", () => {
  it("lists every role the channel is hidden from on a press, not only on hover", async () => {
    const user = userEvent.setup();
    render(<SeenByCell hiddenFrom={["Guest", "Contractor"]} />);

    await user.click(screen.getByRole("button", { name: "Hidden from: Guest, Contractor" }));

    expect((await screen.findAllByRole("listitem")).map((item) => item.textContent)).toEqual(["Guest", "Contractor"]);
  });
});
