import { NativeModules } from "react-native";

import { loadLiveKit } from "@/lib/liveKit";

const mockRequired = jest.fn();
jest.mock("@livekit/react-native", () => {
  mockRequired("@livekit/react-native");
  return {};
});
jest.mock("livekit-client", () => {
  mockRequired("livekit-client");
  return {};
});

// Requiring the SDK without its module throws inside Metro's lazy load, which the app can't catch, so it must never start.
test.each([
  ["neither module", {}],
  ["only WebRTC's", { LKRNWebRTCModule: {} }],
  ["only LiveKit's", { LivekitReactNativeModule: {} }],
])("a build with %s rejects before requiring the SDK", async (_, present) => {
  delete NativeModules.LKRNWebRTCModule;
  delete NativeModules.LivekitReactNativeModule;
  Object.assign(NativeModules, present);

  await expect(loadLiveKit()).rejects.toThrow("LiveKit isn't in this build");
  expect(mockRequired).not.toHaveBeenCalled();
});
