import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { WizardLayout } from "@/components/auth/WizardLayout";

describe("WizardLayout", () => {
  it("calls the back action from the ghost back button", async () => {
    const onBack = vi.fn();
    const user = userEvent.setup();
    render(
      <WizardLayout step={{ current: 2, total: 2 }} title="Last step" subtitle="Almost done." onBack={onBack}>
        <p>step content</p>
      </WizardLayout>,
    );
    await user.click(screen.getByRole("button", { name: /back/i }));
    expect(onBack).toHaveBeenCalledTimes(1);
  });
});
