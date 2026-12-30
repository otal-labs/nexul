import { getStateFromPath } from "expo-router/build/fork/getStateFromPath";

const options = { screens: { "(tabs)": { path: "(tabs)", screens: { board: "board", ticket: "board/ticket/:id", "(sheets)/now": "(sheets)/now" } } } } as never;

// The router sorts its routes once each time it makes their patterns.
const costOf = (path: string, segments: string[]) => {
  const sort = jest.spyOn(Array.prototype, "sort");
  const state = JSON.stringify(getStateFromPath(path, options, segments as never));
  const sorted = sort.mock.calls.length;
  sort.mockRestore();
  return { state, sorted };
};

// Every tap that opens a screen asks which route its path is, and the patched router makes the patterns once (patches/expo-router).
test("a second tap from the same place makes no pattern again, and one from another place answers for itself", () => {
  const first = costOf("/board/ticket/t-1", ["(tabs)", "inbox"]);
  const second = costOf("/board/ticket/t-2", ["(tabs)", "inbox"]);
  const elsewhere = costOf("/board/ticket/t-1", ["(tabs)", "chat"]);

  expect({ first: first.sorted, second: second.sorted, elsewhere: elsewhere.sorted }).toEqual({ first: 1, second: 0, elsewhere: 1 });
  expect(second.state).toBe(first.state.replaceAll("t-1", "t-2"));
  expect(elsewhere.state).toBe(first.state);
});
