import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { beforeAll, describe, expect, it } from "vitest";

import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { focusWhenLive, keepFocusWhileBusy } from "@/lib/keepFocus";

const Row = ({ busy }: { busy: boolean }) => (
  <>
    <button disabled={busy}>Acknowledge</button>
    <button>Deploy</button>
  </>
);

// Busy for a moment after each pick, as a setting saved on its pick is.
const RolePicker = () => {
  const [role, setRole] = useState("none");
  const [busy, setBusy] = useState(false);
  const pick = (next: string) => {
    setRole(next);
    setBusy(true);
    setTimeout(() => setBusy(false), 100);
  };
  return (
    <Select value={role} onValueChange={pick} disabled={busy}>
      <SelectTrigger>
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value="none">Nobody</SelectItem>
        <SelectItem value="watch">Night watch</SelectItem>
      </SelectContent>
    </Select>
  );
};

describe("keepFocusWhileBusy", () => {
  beforeAll(() => keepFocusWhileBusy());

  // jsdom keeps focus on a disabled control where a browser drops it, so the blur stands in for that.
  const goBusy = () => {
    const { rerender } = render(<Row busy={false} />);
    const button = screen.getByRole("button", { name: "Acknowledge" });
    button.focus();
    rerender(<Row busy />);
    button.blur();
    expect(document.body).toHaveFocus();
    return () => rerender(<Row busy={false} />);
  };

  it("gives a control its focus back once its request is done", async () => {
    const done = goBusy();
    done();
    await waitFor(() => expect(screen.getByRole("button", { name: "Acknowledge" })).toHaveFocus());
  });

  it("leaves focus where the person moved it meanwhile", async () => {
    const done = goBusy();
    screen.getByRole("button", { name: "Deploy" }).focus();
    done();
    await new Promise((resolve) => setTimeout(resolve));
    expect(screen.getByRole("button", { name: "Deploy" })).toHaveFocus();
  });

  it("takes no focus after a click on the page itself", async () => {
    const done = goBusy();
    await userEvent.setup().click(document.body);
    done();
    await new Promise((resolve) => setTimeout(resolve));
    expect(document.body).toHaveFocus();
  });

  it("gives a select its focus back when its pick went busy as the list closed", async () => {
    const user = userEvent.setup();
    render(<RolePicker />);
    screen.getByRole("combobox").focus();
    await user.keyboard("{Enter}");
    (await screen.findByRole("option", { name: "Night watch" })).focus();
    await user.keyboard("{Enter}");
    await waitFor(() => expect(screen.getByRole("combobox")).toBeDisabled());
    await waitFor(() => expect(screen.getByRole("combobox")).toHaveFocus());
  });

  it("waits for a busy button a closing dialog hands focus to", async () => {
    const { rerender } = render(<Row busy />);
    const button = screen.getByRole("button", { name: "Acknowledge" });
    focusWhenLive(button);
    expect(button).not.toHaveFocus();
    rerender(<Row busy={false} />);
    await waitFor(() => expect(button).toHaveFocus());
  });
});
