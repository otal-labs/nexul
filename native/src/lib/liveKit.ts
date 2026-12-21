import { NativeModules } from "react-native";

// LiveKit's native module only exists in builds that ship it, so it loads on the first join, never with the app.
let globalsRegistered = false;

export const loadLiveKit = async () => {
  // Metro reports a throw inside a lazy load as fatal rather than rejecting the import, so a missing module is caught first.
  if (!NativeModules.LKRNWebRTCModule || !NativeModules.LivekitReactNativeModule) throw new Error("LiveKit isn't in this build");
  const native = await import("@livekit/react-native");
  if (!globalsRegistered) native.registerGlobals();
  globalsRegistered = true;
  return { AudioSession: native.AudioSession, livekit: await import("livekit-client") };
};

export type LiveKit = Awaited<ReturnType<typeof loadLiveKit>>;
