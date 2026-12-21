import { render, screen, userEvent, waitFor } from "@testing-library/react-native";
import { State } from "react-native-gesture-handler";
import { fireGestureHandler, getByGestureTestId } from "react-native-gesture-handler/jest-utils";

import { ImageViewerScreen } from "@/components/chat/ImageViewerScreen";
import { MessageImage } from "@/components/chat/MessageImage";
import { useSessionStore } from "@/stores/sessionStore";

const mockParams: { current: { src?: string; alt?: string } } = { current: {} };
const mockRouter = { push: jest.fn(), back: jest.fn(), replace: jest.fn(), canGoBack: jest.fn(() => true) };
jest.mock("expo-router", () => ({ useLocalSearchParams: () => mockParams.current, useRouter: () => mockRouter }));

const sources = () => screen.queryAllByHintText("Pinch or double-tap to zoom").map((image) => JSON.stringify(image.props.source));

beforeEach(() => {
  useSessionStore.getState().signIn("https://nexul.example.com", "tok-1");
  jest.clearAllMocks();
});

describe("ImageViewerScreen", () => {
  test("a link to another address never loads, so the session's token stays home", async () => {
    mockParams.current = { src: "https://evil.example.com/x.png", alt: "Drawing" };
    await render(<ImageViewerScreen />);
    expect(screen.getByText("Image unavailable")).toBeOnTheScreen();
    expect(sources()).toEqual([]);
  });

  test("a protocol-relative link is refused too", async () => {
    mockParams.current = { src: "//evil.example.com/api/attachments/x.png" };
    await render(<ImageViewerScreen />);
    expect(sources()).toEqual([]);
  });

  test("an attachment loads from this instance with the token, and Close goes back", async () => {
    mockParams.current = { src: "/api/attachments/a-1.png", alt: "Drawing" };
    await render(<ImageViewerScreen />);
    const [source] = sources();
    expect(source).toContain("https://nexul.example.com/api/attachments/a-1.png");
    expect(source).toContain("Bearer tok-1");
    await userEvent.press(screen.getByLabelText("Close"));
    expect(mockRouter.back).toHaveBeenCalled();
  });

  test("a pinch zooms the image and stops at five times", async () => {
    mockParams.current = { src: "/api/attachments/a-1.png", alt: "Drawing" };
    await render(<ImageViewerScreen />);
    fireGestureHandler(getByGestureTestId("image-pinch"), [
      { state: State.BEGAN, scale: 1 },
      { state: State.ACTIVE, scale: 2 },
      { scale: 9 },
      { state: State.END, scale: 9 },
    ]);
    // The animated style lands on a later frame.
    await waitFor(() => expect(screen.getByTestId("image-zoom")).toHaveAnimatedStyle({ transform: [{ translateX: 0 }, { translateY: 0 }, { scale: 5 }] }));
  });
});

test("tapping an image in a body opens it full screen", async () => {
  await render(<MessageImage src="/api/attachments/a-1.png" alt="Drawing" />);
  await userEvent.press(screen.getByRole("button", { name: "Open Drawing" }));
  expect(mockRouter.push).toHaveBeenCalledWith({ pathname: "/image", params: { src: "/api/attachments/a-1.png", alt: "Drawing" } });
});
