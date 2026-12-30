import { readdirSync, readFileSync } from "node:fs";
import path from "node:path";

const router = path.dirname(require.resolve("expo-router/package.json"));
const androidFiles = readdirSync(path.join(router, "build"), { recursive: true, encoding: "utf8" }).filter((file) => file.endsWith(".android.js"));

// Metro hands the router's Android toolbar this stand-in, and one of its files already calls it as it loads.
test("every file of the router that asks for @expo/ui on Android loads with the stand-in", () => {
  const asking = androidFiles.filter((file) => readFileSync(path.join(router, "build", file), "utf8").includes("@expo/ui"));

  expect(asking.length).toBeGreaterThan(0);
  for (const file of asking) expect(() => jest.requireActual(path.join(router, "build", file))).not.toThrow();
});
