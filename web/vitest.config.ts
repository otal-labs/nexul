import { defineConfig } from "vitest/config";
import react from "@vitejs/plugin-react";
import os from "os";
import path from "path";

export default defineConfig({
  plugins: [react()],
  resolve: {
    alias: {
      "@": path.resolve(__dirname, "./src"),
      // routePermissions.test.ts in client-core reads the apps' sources with the compiler, which only this app installs.
      typescript: path.resolve(__dirname, "./node_modules/typescript"),
      // The shared modules' property tests resolve fast-check from this app too.
      "fast-check": path.resolve(__dirname, "./node_modules/fast-check"),
      "@nexul/client-core": path.resolve(__dirname, "../client-core"),
    },
  },
  // The modules shared with the phone app live beside web/ and their tests run here.
  server: { fs: { allow: [".", "../client-core"] } },
  test: {
    // A worker per core takes 6 GB on a 24-core machine with 28 GB; one per 3 GB changes nothing on GitHub's runners.
    maxWorkers: Math.max(1, Math.min(os.availableParallelism() - 1, Math.floor(os.totalmem() / 3e9))),
    environment: "jsdom",
    // The date tests read British day and month names, so the host locale must not decide them.
    env: { LC_ALL: "en_GB.UTF-8", LANG: "en_GB.UTF-8" },
    setupFiles: ["./src/test/setup.ts"],
    // Only the stylesheet guard reads index.css, as raw text; every other import still gets an empty module.
    css: { include: [/src\/index\.css/] },
    include: ["src/**/*.test.{ts,tsx}", "../client-core/**/*.test.ts"],
    // e2e specs run under vitest.e2e.config.ts inside the e2e docker network.
    exclude: ["e2e/**", "node_modules/**"],
    coverage: {
      provider: "v8",
      // Counts the shared modules too, whose tests run here.
      allowExternal: true,
      reporter: ["text", "lcov"],
      reportsDirectory: "./coverage",
      thresholds: {
        lines: 80,
        branches: 80,
        functions: 80,
        statements: 80,
      },
      exclude: [
        "e2e/**",
        "src/components/ui/**",
        "src/lib/utils.ts",
        "src/test/**",
        "dist/**",
        "coverage/**",
        "**/*.config.*",
        "**/*.d.ts",
        "src/main.tsx",
        "**/client-core/**/*.test.ts",
        "**/client-core/eslint.config.js",
      ],
    },
  },
});
