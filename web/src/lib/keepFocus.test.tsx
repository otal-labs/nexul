import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeAll, describe, expect, it } from "vitest";

import { keepFocusWhileBusy } from "@/lib/keepFocus";

const Row = ({ busy }: { busy: boolean }) => (
  <>
    <button disabled={busy}>Acknowledge</button>
    <button>Deploy</button>
  </>
);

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
});
