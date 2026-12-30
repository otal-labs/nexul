import { readdirSync, readFileSync } from "node:fs";
import { join, relative } from "node:path";

const sheetsDir = join(__dirname, "../app/(sheets)");
const navigator = readFileSync(join(__dirname, "RootNavigator.tsx"), "utf8");

const routeFiles = (dir: string): string[] =>
  readdirSync(dir, { withFileTypes: true }).flatMap((entry) => (entry.isDirectory() ? routeFiles(join(dir, entry.name)) : [join(dir, entry.name)]));

const sheetRoutes = routeFiles(sheetsDir)
  .filter((file) => file.endsWith(".tsx") && !file.endsWith(".test.tsx"))
  .map((file) => `(sheets)/${relative(sheetsDir, file).replace(/\.tsx$/, "")}`);

// A sheet route the root stack doesn't register opens as a full page outside the signed-in guard.
test("every sheet route is registered on the root stack as a sheet", () => {
  expect(sheetRoutes).not.toEqual([]);
  expect(sheetRoutes.filter((route) => !navigator.includes(`<Stack.Screen name="${route}" options={sheetOptions} />`))).toEqual([]);
});
