import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { PeopleCell } from "@/components/accessgrid/PeopleCell";

vi.mock("@/hooks/PeopleHooks", () => ({
  usePersonLookup: () => (id: string) => ({ user_id: id, login: id, display_name: "", avatar_url: "" }),
}));
vi.mock("@/components/accessgrid/PersonPicker", () => ({ PersonPicker: () => <p>picker</p> }));

describe("PeopleCell", () => {
  it("lists every named person on a press, past the faces it shows", async () => {
    const user = userEvent.setup();
    render(<PeopleCell projectName="Acme" userIds={["alice", "bob", "lena", "sam"]} ownersOnly={false} onToggle={() => {}} />);

    await user.click(screen.getByRole("button", { name: "4 people: alice, bob, lena, sam" }));

    expect((await screen.findAllByRole("listitem")).map((item) => item.textContent)).toEqual(["alice", "bob", "lena", "sam"]);
  });

  it("says only Owners see a project that lists nobody", () => {
    const { rerender } = render(<PeopleCell projectName="Acme" userIds={[]} ownersOnly onToggle={() => {}} />);
    expect(screen.getByText("Only Owners")).toBeTruthy();

    rerender(<PeopleCell projectName="Acme" userIds={[]} ownersOnly={false} onToggle={() => {}} />);
    expect(screen.queryByText("Only Owners")).toBeNull();
  });
});
