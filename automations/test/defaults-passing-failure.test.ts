import { describe, expect, test } from "bun:test";
import { DialinClient } from "@otal-labs/nexul-sdk/client";
import type { Automation } from "@otal-labs/nexul-sdk/automation";
import { eventFixtures, type Topic } from "@otal-labs/nexul-sdk/testing";
import crashIntake from "../defaults/crash-intake/index.ts";
import prOpened from "../defaults/pr-opened/index.ts";
import ticketFinished from "../defaults/ticket-finished/index.ts";

const statuses = [
  { id: "s-review", kind: "review", position: 1 },
  { id: "s-done", kind: "done", position: 2 },
];
const answers: Record<string, unknown> = {
  "GET /api/statuses": statuses,
  "GET /api/tickets/t1": { id: "t1", project_id: "p1" },
  "GET /api/tickets/t2": { id: "t2", project_id: "p1" },
  "POST /api/crash-reports": { outcome: "filed", ticket_id: "t1" },
};
const report = { ...eventFixtures["chat.bot_message.posted"], conversation_id: "c1" };
const shipped = [
  { name: "Ticket finished", automation: ticketFinished, topic: "ticket.finished", payload: { ticket: { id: "t1", project_id: "p1" } }, config: {}, calls: 2 },
  { name: "PR opened", automation: prOpened, topic: "git.pr_opened", payload: { pr: { linked_ticket_ids: ["t1", "t2"] } }, config: {}, calls: 5 },
  { name: "Crash intake", automation: crashIntake, topic: "chat.bot_message.posted", payload: report, config: { channel: "c1", projectId: "p1" }, calls: 1 },
] satisfies Array<{ name: string; automation: unknown; topic: Topic; payload: unknown; config: Record<string, unknown>; calls: number }>;

// run hands one event to the automation over the real client, with the server answering the 503 it has for each call fails names,
// and returns the calls that got through and how the run was reported.
async function run(d: (typeof shipped)[number], fails: (nth: number) => boolean) {
  const done: string[] = [];
  let nth = 0;
  const reported = Promise.withResolvers<{ type: string; outcome?: string; error?: string }>();
  const server = Bun.serve({
    port: 0,
    fetch(req, srv) {
      if (srv.upgrade(req)) return undefined;
      const call = `${req.method} ${new URL(req.url).pathname}`;
      if (fails(nth++)) return Response.json({ message: "try again", code: call.startsWith("POST") ? "SEND_AGAIN" : "RETRYABLE" }, { status: 503 });
      done.push(call);
      return Response.json(answers[call] ?? {});
    },
    websocket: {
      message(ws, data) {
        const frame = JSON.parse(String(data)) as { type: string; outcome?: string; error?: string };
        if (frame.type === "announce") {
          ws.send(JSON.stringify({ type: "hello", config_values: d.config, secrets: {} }));
          ws.send(JSON.stringify({ type: "event", run_id: "r1", topic: d.topic, payload: d.payload }));
        }
        if (frame.type === "run_finished" || frame.type === "run_crashed") reported.resolve(frame);
      },
    },
  });
  const client = new DialinClient(d.automation as Automation, { url: `http://127.0.0.1:${server.port}`, token: "dat_x", logger: () => {} });
  const running = client.run();
  try {
    return { done, report: await reported.promise };
  } finally {
    client.stop();
    await running;
    await server.stop(true);
  }
}

// A handler that throws ends its event's only run, so an automation everyone has must outlast one failed call.
describe("a shipped automation", () => {
  test.each(shipped.flatMap((d) => Array.from({ length: d.calls }, (_, nth) => [d.name, nth + 1, d] as const)))(
    "%s does all its work when its call %d fails once",
    async (_name, nth, d) => {
      const well = await run(d, () => false);
      expect(well.done).toHaveLength(d.calls);
      const { done, report } = await run(d, (n) => n === nth - 1);
      expect(done).toEqual(well.done);
      expect(report).toMatchObject({ type: "run_finished", outcome: "success" });
    },
  );
});
