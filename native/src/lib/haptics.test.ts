import * as Haptics from "expo-haptics";
import { Platform } from "react-native";

import { haptics } from "@/lib/haptics";

jest.mock("expo-haptics", () => ({
  ...jest.requireActual("expo-haptics"),
  selectionAsync: jest.fn(() => Promise.resolve()),
  impactAsync: jest.fn(() => Promise.resolve()),
  notificationAsync: jest.fn(() => Promise.resolve()),
}));

const os = Platform.OS;
afterEach(() => {
  Platform.OS = os;
  jest.clearAllMocks();
});

describe("haptics", () => {
  it("fires nothing on the web, where it would buzz the Vibration API", () => {
    Platform.OS = "web";
    haptics.selection();
    haptics.toggle();
    haptics.warning();
    expect(Haptics.selectionAsync).not.toHaveBeenCalled();
    expect(Haptics.impactAsync).not.toHaveBeenCalled();
    expect(Haptics.notificationAsync).not.toHaveBeenCalled();
  });

  it("swallows a phone without a haptics motor instead of failing the press", async () => {
    jest.mocked(Haptics.selectionAsync).mockRejectedValueOnce(new Error("unavailable"));
    expect(() => haptics.selection()).not.toThrow();
    await Promise.resolve();
  });

  it("maps each kind to its feedback", () => {
    haptics.selection();
    haptics.toggle();
    haptics.success();
    haptics.warning();
    expect(Haptics.selectionAsync).toHaveBeenCalledTimes(1);
    expect(Haptics.impactAsync).toHaveBeenCalledWith(Haptics.ImpactFeedbackStyle.Light);
    expect(Haptics.notificationAsync).toHaveBeenNthCalledWith(1, Haptics.NotificationFeedbackType.Success);
    expect(Haptics.notificationAsync).toHaveBeenNthCalledWith(2, Haptics.NotificationFeedbackType.Warning);
  });
});
