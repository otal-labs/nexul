const os = require("os");

module.exports = {
  preset: "jest-expo",
  // As in web/vitest.config.ts: a worker per 3 GB of memory, at most one per core but one.
  maxWorkers: Math.max(1, Math.min(os.availableParallelism() - 1, Math.floor(os.totalmem() / 3e9))),
  setupFiles: ["<rootDir>/jest.setup.ts"],
  // The app imports the SDK's event catalog for its types only; tests also read its topic list and fixtures.
  // A shared module's own imports (Babel's helpers) resolve from this app's node_modules.
  moduleDirectories: ["node_modules", "<rootDir>/node_modules"],
  moduleNameMapper: {
    "^@otal-labs/nexul-sdk/events$": "<rootDir>/../sdk/src/events.generated.ts",
    "^@nexul/client-core/(.*)$": "<rootDir>/../client-core/$1",
    // As metro.config.js has it on Android.
    "^@expo/ui/jetpack-compose(/.*)?$": "<rootDir>/scripts/noExpoUi.js",
  },
  transformIgnorePatterns: [
    "/node_modules/(?!(.pnpm|react-native|@react-native|@react-native-community|expo|@expo|@expo-google-fonts|react-navigation|@react-navigation|@sentry/react-native|native-base|standard-navigation|uniwind|@rn-primitives|react-native-svg))",
  ],
};
