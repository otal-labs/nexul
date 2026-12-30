import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { Stack } from "expo-router";
import { act, fireEvent, renderRouter, screen } from "expo-router/testing-library";

import { fetchAbout } from "@/api/connect";
import { ConnectScreen } from "@/components/connect/ConnectScreen";
import { ManualCodeScreen } from "@/components/connect/ManualCodeScreen";

jest.mock("@/api/connect", () => ({ fetchAbout: jest.fn(), exchangeConnectCode: jest.fn() }));
jest.mock("expo-secure-store", () => ({ getItem: () => null, setItem: jest.fn(), deleteItemAsync: jest.fn() }));

test("Back from a connect link whose code failed leads to the scanner's screen, and the code is sent once", async () => {
  jest.mocked(fetchAbout).mockRejectedValue(new Error("Could not reach the server"));
  await renderRouter(
    {
      _layout: () => (
        <QueryClientProvider client={new QueryClient()}>
          <Stack screenOptions={{ headerShown: false }}>
            <Stack.Protected guard={false}>
              <Stack.Screen name="index" />
            </Stack.Protected>
            <Stack.Screen name="connect" />
          </Stack>
        </QueryClientProvider>
      ),
      index: () => null,
      "connect/_layout": () => <Stack screenOptions={{ headerShown: false }} />,
      "connect/index": ConnectScreen,
      "connect/manual": ManualCodeScreen,
    },
    { initialUrl: "/connect?host=nexul.example.com&code=ABCD-EFGH-JKMN" },
  );
  expect(await screen.findByText(/Could not reach the server/)).toBeTruthy();

  await act(async () => void fireEvent.press(screen.getByRole("button", { name: "Back" })));

  expect(screen.getByRole("button", { name: "Scan the code" })).toBeTruthy();
  expect(screen.queryByText(/Could not reach the server/)).toBeNull();
  expect(fetchAbout).toHaveBeenCalledTimes(1);
});
