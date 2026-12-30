import { QueryClient, QueryClientProvider, useQuery } from "@tanstack/react-query";
import { act, fireEvent, render, screen } from "@testing-library/react-native";
import { useState } from "react";
import { Pressable, Text } from "react-native";

import { defineQuery } from "@/lib/liveQuery";
import { useReadAhead } from "@/lib/readAhead";

const fetchDoc = jest.fn();
const docQuery = defineQuery({ key: "readAheadDoc", fetch: (id: string) => fetchDoc(id) as Promise<string>, refreshes: {} });

const DocScreen = () => <Text>{useQuery(docQuery.options("d1")).data ?? "Loading"}</Text>;

const App = () => {
  const [opened, setOpened] = useState(false);
  const readAhead = useReadAhead();
  const open = () => {
    readAhead(docQuery.options("d1"));
    expect(fetchDoc).toHaveBeenCalledTimes(1);
    setOpened(true);
  };
  return opened ? <DocScreen /> : <Pressable role="button" aria-label="Spec" onPress={open} />;
};

test("a pressed row's screen joins the read the press started, instead of sending a second", async () => {
  let answer: (doc: string) => void = () => undefined;
  fetchDoc.mockReturnValue(new Promise((resolve) => (answer = resolve)));
  await render(
    <QueryClientProvider client={new QueryClient()}>
      <App />
    </QueryClientProvider>,
  );

  await fireEvent(screen.getByRole("button"), "pressIn");
  expect(fetchDoc).not.toHaveBeenCalled();
  await fireEvent.press(screen.getByRole("button"));
  await act(async () => answer("The spec"));

  expect(await screen.findByText("The spec")).toBeTruthy();
  expect(fetchDoc).toHaveBeenCalledTimes(1);
});
