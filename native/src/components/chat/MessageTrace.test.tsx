import { render, screen, userEvent } from "@testing-library/react-native";
import { Share } from "react-native";

import { MessageBody } from "@/components/chat/MessageBody";
import { useSessionStore } from "@/stores/sessionStore";

const mockPush = jest.fn();
jest.mock("expo-router", () => ({ useRouter: () => ({ push: mockPush }), router: { push: jest.fn() } }));
jest.mock("@/hooks/WorkspaceHooks", () => ({ useAreaAccess: () => () => true , areaAccessNow: () => () => true }));

test("a zip in a thread opens its steps and shares a link to the zip, while any other file stays a plain link", async () => {
  const share = jest.spyOn(Share, "share").mockResolvedValue({ action: "sharedAction" });
  useSessionStore.setState({ host: "https://acme.example.com" });
  await render(<MessageBody body={"Failed on checkout\n[trace.zip](/api/attachments/a-1)\n[log.txt](/api/attachments/a-2)"} />);
  const user = userEvent.setup();

  await user.press(screen.getByRole("button", { name: "Steps of trace.zip" }));
  expect(mockPush).toHaveBeenCalledWith({ pathname: "/chat/trace/[id]", params: { id: "a-1", name: "trace.zip" } });

  await user.press(screen.getByRole("button", { name: "Share a link to trace.zip" }));
  expect(share).toHaveBeenCalledWith({ message: "https://acme.example.com/api/attachments/a-1", title: "trace.zip" });
  expect(screen.queryByRole("button", { name: /log\.txt/ })).toBeNull();
});
