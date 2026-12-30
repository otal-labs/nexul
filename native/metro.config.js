const path = require("path");
const { getDefaultConfig } = require("expo/metro-config");
const { withUniwindConfig } = require("uniwind/metro");

const config = getDefaultConfig(__dirname);

// The modules shared with the web app live beside native/; tsconfig's paths name them, and Metro watches the folder.
config.watchFolders = [...config.watchFolders, path.resolve(__dirname, "../client-core")];

// Metro sizes its pool from the core count; past eight workers a cold bundle gets no faster, only heavier.
config.maxWorkers = Math.min(config.maxWorkers, 8);
// Expo's own store, moved out of the temp folder, where every checkout shares one cache and one's --clear empties them all.
const { constructor: FileStore } = config.cacheStores[0];
config.cacheStores = [new FileStore({ root: path.join(__dirname, ".expo/metro-cache") })];

// expo-router's own Android toolbar brings Jetpack Compose: 80 modules, and a native one that names a hundred views, at every start.
const noExpoUi = require.resolve("./scripts/noExpoUi.js");
const { resolveRequest } = config.resolver;
config.resolver.resolveRequest = (context, name, platform) => {
  if (platform === "android" && /^@expo\/ui(\/|$)/.test(name)) return { type: "sourceFile", filePath: noExpoUi };
  return (resolveRequest ?? context.resolveRequest)(context, name, platform);
};

module.exports = withUniwindConfig(config, {
  cssEntryFile: "./src/global.css",
  dtsFile: "./src/uniwind-types.d.ts",
});
