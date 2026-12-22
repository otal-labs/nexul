import { describe, expect, it } from "vitest";

import { jobTitle, storedJobName, type StackJob } from "@/models/StackJob";

const job = (over: Partial<StackJob>): StackJob => ({
  id: "j-1", stack_id: "s-1", name: "worker, */15 * * * *", cron: "*/15 * * * *", timezone: "UTC", service: "worker", command: "./refresh-cache.sh --all", enabled: true, ...over,
});

describe("jobTitle", () => {
  it.each([
    ["its command when nobody named it", {}, "./refresh-cache.sh --all"],
    ["the first line that does something, when there are more", { command: "# digest\n./send.sh\necho done" }, "./send.sh …"],
    ["the name someone gave it", { name: "Refresh" }, "Refresh"],
    ["its service and schedule to a viewer who can't read the command", { command: "" }, "worker, every 15 minutes"],
    ["the server's name when the schedule has no plain words", { command: "", name: "worker, 1 2 3 4 *", cron: "1 2 3 4 *" }, "worker, 1 2 3 4 *"],
    ["its command also when the server cut the name", { service: "w".repeat(90), name: `${"w".repeat(79)}…` }, "./refresh-cache.sh --all"],
  ])("is %s", (_, over, title) => {
    expect(jobTitle(job(over))).toBe(title);
  });
});

describe("storedJobName", () => {
  it("leaves a name alone that only starts like the server's", () => {
    expect(storedJobName("worker, but better", "worker")).toBe("worker, but better");
  });
});
