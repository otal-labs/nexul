import { defineConfig } from "vitest/config";

// End-to-end config: runs the browser (Playwright) and API/MCP specs against
// a live stack, inside the e2e docker network (see docker-compose.e2e.yml).
// Separate from the unit config so `bun run test` stays fast and hermetic.
export default defineConfig({
  test: {
    // Specs live under e2e/; unit tests are *.test.tsx, so *.spec.ts only
    // matches the e2e suite. Use a rootless pattern — a config-dir-relative
    // prefix resolves differently inside the container.
    include: ["**/*.spec.ts"],
    globalSetup: ["./e2e/setup/global.ts"],
    environment: "node",
    // Files run in parallel: vitest 3.2 failed to find any test with a
    // serialization setting (fileParallelism:false, maxForks:1), not tried
    // again on 5. So specs must not mutate shared user state; the onboarding
    // spec, which flips wizard flags, runs as its own phase after the suite.
    pool: "forks",
    testTimeout: 60_000,
    hookTimeout: 60_000,
  },
});
