import "react-native-gesture-handler/jestSetup";
import { timeoutManager } from "@tanstack/react-query";
import { setUpTests } from "react-native-reanimated";
import { configure } from "@testing-library/react-native/pure";

// TanStack's cache timers (five minutes by default) kept a lone test file's process open after its tests; unref'd, they don't.
const unref = <T,>(id: T): T => {
  (id as { unref?: () => void }).unref?.();
  return id;
};
timeoutManager.setTimeoutProvider({
  setTimeout: (callback, delay) => unref(setTimeout(callback, delay)),
  clearTimeout: (id) => clearTimeout(id),
  setInterval: (callback, delay) => unref(setInterval(callback, delay)),
  clearInterval: (id) => clearInterval(id),
});

// Native modules every screen test reaches through the app's stores and query client; tests may still override them.
jest.mock("expo-sqlite/kv-store", () => {
  const store = new Map<string, string>();
  return {
    __esModule: true,
    default: {
      getItemSync: (key: string) => store.get(key) ?? null,
      setItemSync: (key: string, value: string) => store.set(key, value),
      removeItemSync: (key: string) => store.delete(key),
    },
  };
});

jest.mock("expo-network", () => ({
  addNetworkStateListener: () => ({ remove: () => undefined }),
  getNetworkStateAsync: () => Promise.resolve({ isConnected: true }),
}));

// Worklets need the native runtime; their mock runs every animation to its end state synchronously.
jest.mock("react-native-worklets", () => jest.requireActual("react-native-worklets/lib/module/mock"));
setUpTests();

// Screens read the status bar inset; the library's own mock gives every inset as zero.
jest.mock("react-native-safe-area-context", () => jest.requireActual("react-native-safe-area-context/jest/mock").default);

// The WebView is a native view; the fake is a View that keeps its props, so a test reads what the page was given.
jest.mock("react-native-webview", () => {
  const { createElement } = jest.requireActual("react");
  const { View } = jest.requireActual("react-native");
  return { WebView: (props: object) => createElement(View, { testID: "webview", ...props }) };
});

// The testing library reads hidden text into a control's name, which no phone does, so a glyph with no label is an empty hidden box here.
jest.mock("@/components/ui/glyphs", () => {
  const { createElement } = jest.requireActual("react");
  const { View } = jest.requireActual("react-native");
  const glyphs = jest.requireActual("@/components/ui/glyphs");
  const spoken = ([name, Glyph]: [string, unknown]) => [
    name,
    (props: { "aria-label"?: string }) => (props["aria-label"] ? createElement(Glyph, props) : createElement(View, { "aria-hidden": true })),
  ];
  return Object.fromEntries((Object.entries(glyphs) as [string, unknown][]).map(spoken));
});

// findBy and waitFor give up on a wall-clock timer without a last look, so a starved process missed text already on screen at 1s.
configure({ asyncUtilTimeout: 3000 });
