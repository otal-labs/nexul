import { act, fireEvent, render, screen } from "@testing-library/react-native";
import { AppState, Linking } from "react-native";

import { ScanCodeScreen } from "@/components/connect/ScanCodeScreen";

jest.mock("expo-router", () => ({ useRouter: () => ({ back: jest.fn(), replace: jest.fn() }) }));

let mockPermission: { granted: boolean; canAskAgain: boolean };
const mockRequest = jest.fn(async () => mockPermission);
const mockGet = jest.fn(async () => mockPermission);
jest.mock("expo-camera", () => ({ CameraView: () => null, useCameraPermissions: () => [mockPermission, mockRequest, mockGet] }));

beforeEach(() => {
  mockRequest.mockClear();
  mockGet.mockClear();
});

test("a camera the phone still asks for is asked for", async () => {
  mockPermission = { granted: false, canAskAgain: true };
  await render(<ScanCodeScreen />);

  await act(async () => void fireEvent.press(screen.getByRole("button", { name: "Allow the camera" })));

  expect(mockRequest).toHaveBeenCalledTimes(1);
});

test("a camera refused for good opens the phone's settings, and is read again on the way back", async () => {
  mockPermission = { granted: false, canAskAgain: false };
  const open = jest.spyOn(Linking, "openSettings").mockResolvedValue(undefined);
  const listen = jest.mocked(AppState.addEventListener);
  listen.mockClear();
  await render(<ScanCodeScreen />);

  await act(async () => void fireEvent.press(screen.getByRole("button", { name: "Open the phone's settings" })));
  expect(open).toHaveBeenCalledTimes(1);
  expect(mockRequest).not.toHaveBeenCalled();

  await act(async () => listen.mock.calls.forEach(([, change]) => change("active")));
  expect(mockGet).toHaveBeenCalledTimes(1);
});
