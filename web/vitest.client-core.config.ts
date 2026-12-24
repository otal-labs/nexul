import { defineConfig } from "vitest/config";
import base from "./vitest.config";

// The nightly mutation run starts in client-core and loads only the shared modules' tests, resolved from this app.
// routePermissions.test.ts reads the modules' source text, which the mutation run has rewritten by then.
export default defineConfig({
  ...base,
  root: __dirname,
  test: { ...base.test, include: ["../client-core/**/*.test.ts"], exclude: ["../client-core/routePermissions.test.ts"] },
});
