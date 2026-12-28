// @vitest-environment node
import { describe, expect, it } from "vitest";

import { stackFollower } from "@/hooks/StackHooks";
import { stackDatabaseFollower } from "@/hooks/StackDatabaseHooks";
import { stackJobFollower } from "@/hooks/StackJobHooks";
import { followFrame, isStale, seeded } from "@/test/followFrame";

const histories = () =>
  seeded([
    [["getStackDeploys", "s-1"], { items: [{ id: "d-1", stack_id: "s-1", status: "building" }], total: 1, last_healthy: null }],
    [["getStackDeploys", "s-2"], { items: [{ id: "d-2", stack_id: "s-2", status: "healthy" }], total: 1, last_healthy: null }],
  ]);

describe("the stack follower", () => {
  const stale = (client: ReturnType<typeof histories>) => [isStale(client, ["getStackDeploys", "s-1"]), isStale(client, ["getStackDeploys", "s-2"])];

  it("refetches only the history of the stack a frame names when its deploy's status moves", async () => {
    const client = histories();
    await followFrame(stackFollower, "deploy.updated", { id: "d-1", status: "healthy", stack_id: "s-1" }, client);
    expect(stale(client)).toEqual([true, false]);
  });

  it("refetches the named stack's history for a deploy it does not hold yet", async () => {
    const client = histories();
    await followFrame(stackFollower, "deploy.updated", { id: "d-9", status: "pending", stack_id: "s-2" }, client);
    expect(stale(client)).toEqual([false, true]);
  });

  it("leaves the history alone for a log batch, which keeps the deploy's status", async () => {
    const client = histories();
    await followFrame(stackFollower, "deploy.updated", { id: "d-1", status: "building", stack_id: "s-1" }, client);
    expect(stale(client)).toEqual([false, false]);
  });

  it("reads the named stack's services again once its deploy ended, and not while it runs", async () => {
    const client = seeded([[["getStackServices", "s-1"], []], [["getStackServices", "s-2"], []]]);
    const fresh = () => [isStale(client, ["getStackServices", "s-1"]), isStale(client, ["getStackServices", "s-2"])];
    await followFrame(stackFollower, "deploy.updated", { id: "d-1", status: "building", stack_id: "s-1" }, client);
    expect(fresh()).toEqual([false, false]);
    await followFrame(stackFollower, "deploy.updated", { id: "d-1", status: "healthy", stack_id: "s-1" }, client);
    expect(fresh()).toEqual([true, false]);
  });

  const row = { id: "s-1", name: "Shop", last_deploy: { status: "building", at: "" } };
  const catalog = () =>
    seeded([
      [["getStacks", "all"], []],
      [["getStacks", "catalog", { q: "" }], { pages: [{ items: [row], total: 1, passing: 0 }], pageParams: [0] }],
      [["getStack", "s-1"], { id: "s-1", runbooks: [{ doc_id: "doc-1", title: "Restore", snippet: "" }] }],
      [["getStack", "s-2"], { id: "s-2" }],
    ]);
  const catalogStale = (client: ReturnType<typeof catalog>) => isStale(client, ["getStacks", "catalog", { q: "" }]);

  it.each([
    ["service.created", { stack: { id: "s-9" } }],
    ["service.updated", { stack: { id: "s-1" } }],
    ["service.deleted", { id: "s-1" }],
    ["stack.ownership_changed", { stack_id: "s-1" }],
    ["stack.runbooks_changed", { stack_id: "s-1" }],
    ["stack.checks_changed", { stack_id: "s-1" }],
    ["service.container_stopped", { stack_id: "s-1" }],
    ["deploy.updated", { id: "d-1", status: "healthy", stack_id: "s-1" }],
  ])("refetches an open catalog on %s", async (topic, payload) => {
    const client = catalog();
    await followFrame(stackFollower, topic, payload, client);
    expect(catalogStale(client)).toBe(true);
  });

  it.each([
    ["service.created", { stack: { id: "s-9", project_id: "proj-1" } }, [true, true, false]],
    ["service.updated", { stack: { id: "s-1", project_id: "proj-1" } }, [true, true, false]],
    ["service.deleted", { id: "s-1", project_id: "proj-1" }, [true, true, false]],
    ["service.deleted", { id: "s-9", name: "gateway" }, [true, false, false]],
  ])("refetches the every-project list and the stack's own project's on %s, and no other project's", async (topic, payload, stale) => {
    const keys = [["getStacks", "all"], ["getStacks", "proj-1"], ["getStacks", "proj-2"]];
    const client = seeded(keys.map((key) => [key, []]));
    await followFrame(stackFollower, topic, payload, client);
    expect(keys.map((key) => isStale(client, key))).toEqual(stale);
  });

  it("refetches the project's list a moved stack left too, which the frame doesn't name", async () => {
    const lists: [string[], unknown][] = [[["getStacks", "all"], [{ id: "s-1" }]], [["getStacks", "proj-1"], [{ id: "s-1" }]], [["getStacks", "proj-2"], []], [["getStacks", "proj-3"], [{ id: "s-3" }]]];
    const client = seeded(lists);
    await followFrame(stackFollower, "service.updated", { stack: { id: "s-1", project_id: "proj-2" } }, client);
    expect(lists.map(([key]) => isStale(client, key))).toEqual([true, true, true, false]);
  });

  it("leaves the catalog alone for a log batch, and for a deploy of a stack it doesn't list", async () => {
    const client = catalog();
    await followFrame(stackFollower, "deploy.updated", { id: "d-1", status: "building", stack_id: "s-1" }, client);
    await followFrame(stackFollower, "deploy.updated", { id: "d-2", status: "healthy", stack_id: "s-2" }, client);
    expect(catalogStale(client)).toBe(false);
  });

  it("rereads the jobs of a stack that was changed, which say that it moved to another machine", async () => {
    const client = seeded([[["getStackJobs", "s-1"], []], [["getStackJobs", "s-2"], []]]);
    await followFrame(stackJobFollower, "service.updated", { stack: { id: "s-1" } }, client);
    expect([isStale(client, ["getStackJobs", "s-1"]), isStale(client, ["getStackJobs", "s-2"])]).toEqual([true, false]);
  });

  it("rereads the jobs and the database of a stack that deployed, which name the machine it moved from until then", async () => {
    const keys = ["s-1", "s-2"].flatMap((id) => [["getStackJobs", id], ["getStackDatabase", id]]);
    const client = seeded(keys.map((key) => [key, {}]));
    const deployed = (status: string) =>
      Promise.all([stackJobFollower, stackDatabaseFollower].map((follower) => followFrame(follower, "deploy.updated", { id: "d-1", status, stack_id: "s-1" }, client)));
    await deployed("building");
    expect(keys.filter((key) => isStale(client, key))).toEqual([]);
    await deployed("healthy");
    expect(keys.filter((key) => isStale(client, key))).toEqual([["getStackJobs", "s-1"], ["getStackDatabase", "s-1"]]);
  });

  it("rereads the open page of a deleted stack, and no other stack's", async () => {
    const client = catalog();
    await followFrame(stackFollower, "service.deleted", { id: "s-1" }, client);
    expect([isStale(client, ["getStack", "s-1"]), isStale(client, ["getStack", "s-2"])]).toEqual([true, false]);
  });

  it.each([
    ["a role's rule on a doc", "access.grant.changed", { resource_type: "doc", resource_id: "doc-1", role_id: "r-1" }, true],
    ["a role's rule on a folder", "access.grant.changed", { resource_type: "folder", resource_id: "f-1", role_id: "r-1" }, true],
    ["a folder moved under another's rules", "doc.folder.updated", { folder: { id: "f-1", parent_id: "f-2" }, previous_parent_id: "" }, true],
    ["a folder renamed in place", "doc.folder.updated", { folder: { id: "f-1", parent_id: "f-2" }, previous_parent_id: "f-2" }, false],
    ["a folder deleted, its docs moved out", "doc.folder.deleted", { folder: { id: "f-1" }, moved_to_folder_id: "f-2" }, true],
  ])("rereads an open stack's runbooks after %s: %s", async (_case, topic, payload, reread) => {
    const client = seeded([
      [["getStack", "s-1"], { id: "s-1" }],
      [["getStack", "s-1", "ownership"], { owner: "alice" }],
    ]);
    await followFrame(stackFollower, topic, payload, client);
    expect([isStale(client, ["getStack", "s-1"]), isStale(client, ["getStack", "s-1", "ownership"])]).toEqual([reread, false]);
  });

  it("rereads on doc.updated only a stack that has the doc as a runbook", async () => {
    const client = catalog();
    await followFrame(stackFollower, "doc.updated", { doc: { id: "doc-2" } }, client);
    expect(isStale(client, ["getStack", "s-1"])).toBe(false);
    await followFrame(stackFollower, "doc.updated", { doc: { id: "doc-1" } }, client);
    expect([isStale(client, ["getStack", "s-1"]), isStale(client, ["getStack", "s-2"])]).toEqual([true, false]);
  });

  it("refetches the read of the stack an update frame names, so another editor's environment shows, and no other stack's", async () => {
    const client = seeded([
      [["getStack", "s-1"], { id: "s-1" }],
      [["getStack", "s-2"], { id: "s-2" }],
    ]);
    await followFrame(stackFollower, "service.updated", { stack: { id: "s-1" } }, client);
    expect([isStale(client, ["getStack", "s-1"]), isStale(client, ["getStack", "s-2"])]).toEqual([true, false]);
  });

  it.each(["service.container_stopped", "service.container_recovered", "service.degraded_started", "service.degraded_ended", "stack.error_rate_crossed", "stack.error_rate_recovered", "service.secrets_changed", "stack.runbooks_changed"])(
    "refetches only the read of the stack %s names, since that read carries its open outages, error-rate episode and runbooks",
    async (topic) => {
      const client = seeded([
        [["getStack", "s-1"], { id: "s-1" }],
        [["getStack", "s-2"], { id: "s-2" }],
        [["getStackServices", "s-1"], []],
      ]);
      await followFrame(stackFollower, topic, { stack_id: "s-1", service: "web", outage_id: "o-1" }, client);
      expect([isStale(client, ["getStack", "s-1"]), isStale(client, ["getStack", "s-2"]), isStale(client, ["getStackServices", "s-1"])]).toEqual([true, false, false]);
    },
  );

  it("refetches only the services of the stack in which one was stopped by hand", async () => {
    const client = seeded([
      [["getStack", "s-1"], { id: "s-1" }],
      [["getStackServices", "s-1"], []],
      [["getStackServices", "s-2"], []],
    ]);
    await followFrame(stackFollower, "service.status_changed", { stack_id: "s-1", service_id: "c-1", service: "web", stopped: true }, client);
    expect([isStale(client, ["getStack", "s-1"]), isStale(client, ["getStackServices", "s-1"]), isStale(client, ["getStackServices", "s-2"])]).toEqual([false, true, false]);
  });

  it.each(["role.updated", "workspace.member.updated", "workspace.member.removed"])("refetches on %s only an ownership whose role's rota it can move", async (topic) => {
    const client = seeded([
      [["getStack", "s-1"], { id: "s-1" }],
      [["getStack", "s-1", "ownership"], { owner: "", owner_role: "r-1", roles: [{ id: "r-1", name: "Web team", on_now: "alice" }] }],
      [["getStack", "s-2", "ownership"], { owner: "alice" }],
    ]);
    await followFrame(stackFollower, topic, { workspace_id: "ws-1" }, client);
    expect([isStale(client, ["getStack", "s-1", "ownership"]), isStale(client, ["getStack", "s-1"]), isStale(client, ["getStack", "s-2", "ownership"])]).toEqual([true, false, false]);
  });

  it("refetches the stack lists and the named stack's reads when its rule changes, and nothing for another entity's", async () => {
    const client = seeded([
      [["getStacks", "all"], []],
      [["getStack", "s-1"], { id: "s-1" }],
      [["getStack", "s-2"], { id: "s-2" }],
      [["getStackDeploys", "s-1"], { items: [], total: 0, last_healthy: null }],
    ]);
    const marks = () => [["getStacks", "all"], ["getStack", "s-1"], ["getStack", "s-2"], ["getStackDeploys", "s-1"]].map((key) => isStale(client, key));
    await followFrame(stackFollower, "access.grant.changed", { resource_type: "play", resource_id: "s-1" }, client);
    expect(marks()).toEqual([false, false, false, false]);
    await followFrame(stackFollower, "access.grant.changed", { resource_type: "stack", resource_id: "s-1" }, client);
    expect(marks()).toEqual([true, true, false, true]);
  });
});
