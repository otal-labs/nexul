import { fireEvent, render, screen } from "@testing-library/react-native";

import { RefreshList } from "@/components/RefreshList";

// React Native's own mock drops every prop; this one is a View that keeps them.
jest.mock("react-native/Libraries/Components/RefreshControl/RefreshControl", () => {
  const { createElement } = jest.requireActual<typeof import("react")>("react");
  return { __esModule: true, default: (props: object) => createElement("View", props) };
});

const list = (refreshing: boolean) => <RefreshList testID="list" refreshing={refreshing} onRefresh={() => undefined} />;
const spinning = () => screen.getByTestId("list").props.refreshing as boolean;

// A list opened from its kept answer is read again at once, and a spinner over it would be the loader it saves.
test("the spinner shows for a pull and until that read ends, never for a read nobody pulled for", async () => {
  await render(list(true));
  expect(spinning()).toBe(false);

  await screen.rerender(list(false));
  await fireEvent(screen.getByTestId("list"), "refresh");
  await screen.rerender(list(true));
  expect(spinning()).toBe(true);

  await screen.rerender(list(false));
  await screen.rerender(list(true));
  expect(spinning()).toBe(false);
});
