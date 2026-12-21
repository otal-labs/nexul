import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, userEvent, waitFor } from "@testing-library/react-native";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { MissedMailSheet } from "@/components/settings/MissedMailSheet";
import { getMailPreferenceKey } from "@/hooks/EmailHooks";

jest.mock("@/api/client", () => ({
  api: { get: jest.fn(), put: jest.fn() },
}));

const mockBack = jest.fn();
jest.mock("expo-router", () => ({
  useRouter: () => ({ back: mockBack }),
}));

let client: QueryClient;

const renderSheet = () => {
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <MissedMailSheet />
    </QueryClientProvider>,
  );
};

beforeEach(() => {
  jest.mocked(api.get).mockReset().mockResolvedValue({ address: "alice@example.com", level: "off", mail_on: true });
  jest.mocked(api.put).mockReset();
  mockBack.mockReset();
});

describe("MissedMailSheet", () => {
  test("a refused address keeps the sheet open with the server's reason", async () => {
    jest.mocked(api.put).mockRejectedValue(new ApiError(400, { message: "not an email address", code: "INVALID" }, "PUT failed: 400"));
    await renderSheet();
    const user = userEvent.setup();

    await user.clear(await screen.findByLabelText("Address"));
    await user.type(screen.getByLabelText("Address"), "alice");
    await user.press(screen.getByRole("button", { name: "Save" }));

    expect(await screen.findByText(/not an email address/)).toBeTruthy();
    expect(mockBack).not.toHaveBeenCalled();
  });

  test("an address changed elsewhere while the sheet is open shows, and Save stays off", async () => {
    await renderSheet();
    expect(await screen.findByDisplayValue("alice@example.com")).toBeTruthy();

    jest.mocked(api.get).mockResolvedValue({ address: "bob@example.com", level: "off", mail_on: true });
    await act(() => client.invalidateQueries({ queryKey: [getMailPreferenceKey] }));

    expect(await screen.findByDisplayValue("bob@example.com")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
  });

  test("saves the picked level with the stored address and closes", async () => {
    jest.mocked(api.put).mockResolvedValue({ address: "alice@example.com", level: "mentions", mail_on: true });
    await renderSheet();
    const user = userEvent.setup();

    expect(await screen.findByRole("button", { name: "Save" })).toBeDisabled();
    await user.press(screen.getByRole("radio", { name: "Mentions only" }));
    await user.press(screen.getByRole("button", { name: "Save" }));

    await waitFor(() => expect(api.put).toHaveBeenCalledWith("/api/email/preference", { address: "alice@example.com", level: "mentions" }));
    await waitFor(() => expect(mockBack).toHaveBeenCalled());
  });
});
