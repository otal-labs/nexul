import { QueryClient, QueryClientProvider, focusManager, useQuery } from "@tanstack/react-query";
import { act, screen } from "@testing-library/react-native";
import { Stack, Tabs, router } from "expo-router";
import { renderRouter } from "expo-router/testing-library";
import { Text } from "react-native";

import { readsPerScreen } from "@/components/screen/ScreenReads";
import { followReturns } from "@/lib/returnReads";

const reads: string[] = [];
const Reader = ({ name }: { name: string }) => {
  useQuery({ queryKey: [name], queryFn: () => reads.push(name) });
  return <Text>{`on ${name}`}</Text>;
};

const client = new QueryClient({ defaultOptions: { queries: { refetchOnWindowFocus: "always" } } });
followReturns(client);

const TabStack = () => <Stack screenLayout={readsPerScreen} />;
// The router moves on timers renderRouter fakes.
const settle = (step: () => void) =>
  act(async () => {
    step();
    await jest.runAllTimersAsync();
  });
const readsDuring = async (run: () => void) => {
  reads.length = 0;
  await settle(run);
  return [...reads];
};

afterEach(() => focusManager.setFocused(undefined));

// The app's navigators decide which screen is in front, two deep: a tab, and the top of that tab's stack.
test("a return reads the screen in front, a tab left behind reads its top screen when it is shown, and the list under that one on the way back", async () => {
  await renderRouter(
    {
      _layout: () => (
        <QueryClientProvider client={client}>
          <Tabs />
        </QueryClientProvider>
      ),
      "inbox/_layout": TabStack,
      "inbox/index": () => <Reader name="inbox" />,
      "board/_layout": TabStack,
      "board/index": () => <Reader name="board" />,
      "board/ticket/[id]": () => <Reader name="ticket" />,
    },
    { initialUrl: "/board" },
  );
  await settle(() => router.push("/board/ticket/t-1"));
  await settle(() => router.navigate("/inbox"));
  await screen.findByText("on inbox");

  const back = await readsDuring(() => [false, true].forEach((front) => focusManager.setFocused(front)));
  const shown = await readsDuring(() => router.navigate("/board/ticket/t-1"));
  const under = await readsDuring(() => router.back());

  expect({ back, shown, under }).toEqual({ back: ["inbox"], shown: ["ticket"], under: ["board"] });
  expect(await readsDuring(() => router.navigate("/inbox"))).toEqual([]);
});
