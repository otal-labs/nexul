// LiveKit's native module only exists in builds that ship it, so it loads on the first join, never with the app.
let globalsRegistered = false;

export const loadLiveKit = async () => {
  const native = await import("@livekit/react-native");
  if (!globalsRegistered) native.registerGlobals();
  globalsRegistered = true;
  return { AudioSession: native.AudioSession, livekit: await import("livekit-client") };
};

export type LiveKit = Awaited<ReturnType<typeof loadLiveKit>>;
