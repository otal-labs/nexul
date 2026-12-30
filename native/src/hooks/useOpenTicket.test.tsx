import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, renderRouter, screen } from "expo-router/testing-library";
import { Stack, Tabs, useRouter } from "expo-router";
import { Pressable, Text } from "react-native";

import { api } from "@/api/client";
import { useOpenTicket } from "@/hooks/useOpenTicket";

jest.mock("expo-secure-store", () => ({ getItem: () => null, setItem: jest.fn(), deleteItemAsync: jest.fn() }));
jest.mock("@/api/client", () => ({ api: { get: jest.fn(() => new Promise(() => undefined)) } }));

const Inbox = () => {
  const router = useRouter();
  const openTicket = useOpenTicket();
  return (
    <>
      <Pressable role="button" aria-label="Open" onPress={() => openTicket("t-1")} />
      <Pressable role="button" aria-label="Sheet" onPress={() => router.push("/sheet" as never)} />
    </>
  );
};

const Sheet = () => {
  const openTicket = useOpenTicket(true);
  return <Pressable role="button" aria-label="Open from the sheet" onPress={() => openTicket("t-1")} />;
};

const Ticket = () => {
  const router = useRouter();
  return <Pressable role="button" aria-label="Back" onPress={() => router.back()} />;
};

const press = (name: string) => act(async () => void fireEvent.press(screen.getByRole("button", { name })));

test.each([[["Open"]], [["Sheet", "Open from the sheet"]]])("a ticket opened from another tab has the board under it: %s", async (presses) => {
  await renderRouter(
    {
      _layout: () => (
        <QueryClientProvider client={new QueryClient()}>
          <Stack screenOptions={{ headerShown: false }} />
        </QueryClientProvider>
      ),
      sheet: Sheet,
      "(tabs)/_layout": { unstable_settings: { initialRouteName: "inbox" }, default: () => <Tabs backBehavior="history" screenOptions={{ headerShown: false }} /> },
      "(tabs)/inbox": Inbox,
      "(tabs)/board/_layout": { unstable_settings: { initialRouteName: "index" }, default: () => <Stack screenOptions={{ headerShown: false }} /> },
      "(tabs)/board/index": () => <Text>The board</Text>,
      "(tabs)/board/ticket/[id]": Ticket,
    },
    { initialUrl: "/inbox" },
  );

  for (const name of presses) await press(name);
  expect(api.get).toHaveBeenCalledWith("/api/tickets/t-1");

  await press("Back");
  expect(screen.getByText("The board")).toBeTruthy();
});
