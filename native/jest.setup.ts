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

// The answers kept on disk: empty here, and what is written goes nowhere. keptAnswers.test.tsx runs them on a real SQLite.
jest.mock("expo-sqlite", () => ({
  defaultDatabaseDirectory: "",
  deleteDatabaseSync: () => undefined,
  openDatabaseSync: () => ({
    execSync: () => undefined,
    closeSync: () => undefined,
    getFirstSync: () => null,
    runSync: () => undefined,
    withTransactionSync: (work: () => void) => work(),
  }),
}));
// React Native installs it natively.
globalThis.requestIdleCallback ??= (run) => {
  run({ didTimeout: false, timeRemaining: () => 0 });
  return 0;
};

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

// findBy and waitFor give up on a wall-clock timer without a last look, so a starved process missed text already on screen at 1s.
configure({ asyncUtilTimeout: 3000 });
