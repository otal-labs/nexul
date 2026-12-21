import { render, screen, userEvent } from "@testing-library/react-native";

import { RefusedSignOut } from "@/components/connect/RefusedSignOut";
import { haptics } from "@/lib/haptics";

const mockSignOut = jest.fn();
jest.mock("@/hooks/SessionHooks", () => ({ useSignOut: () => ({ mutate: mockSignOut, isPending: false }) }));
jest.mock("@/lib/haptics", () => ({ haptics: { warning: jest.fn() } }));

describe("RefusedSignOut", () => {
  test("warns once, on the confirm that signs out, not on the tap that opens it", async () => {
    await render(<RefusedSignOut />);
    const user = userEvent.setup();

    await user.press(screen.getByRole("button", { name: "Sign out" }));
    expect(haptics.warning).not.toHaveBeenCalled();
    await user.press(screen.getByRole("button", { name: "Confirm sign out" }));

    expect(haptics.warning).toHaveBeenCalledTimes(1);
    expect(mockSignOut).toHaveBeenCalledTimes(1);
  });
});
