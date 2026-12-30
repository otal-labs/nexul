// Stands in for @expo/ui on Android (metro.config.js): expo-router's toolbar, which the app never draws, loads it with every start.
const nothing = () => undefined;
module.exports = new Proxy({}, { get: () => nothing });
