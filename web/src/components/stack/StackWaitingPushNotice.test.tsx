import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { expect, it } from "vitest";

import type { WaitingPush } from "@nexul/client-core/deployPages";

import { StackWaitingPushNotice } from "@/components/stack/StackWaitingPushNotice";
import { makeStack } from "@/test/makeStack";

const push: WaitingPush = { commit: "fa31c2e0d1b2c3d4e5f6", branch: "main", since: "2026-12-22T10:00:00Z", waits_for: "deploy", deploy_id: "d-1" };

it.each([
  [push, "fa31c2e deploys once the current deploy ends."],
  [{ ...push, waits_for: "runner", manager: "1Password" } as const, "fa31c2e deploys once a runner on edge-1 that reads 1Password connects."],
  [{ ...push, waits_for: "start" } as const, "fa31c2e is about to deploy."],
])("says which commit waits and for what: %#", (waiting, text) => {
  render(
    <MemoryRouter>
      <StackWaitingPushNotice stack={makeStack({ id: "s-1", machine: "edge-1" })} push={waiting} />
    </MemoryRouter>,
  );
  const notice = screen.getByRole("status");
  expect(notice).toHaveTextContent(`A push to main is waiting${text}`);
  expect(screen.queryAllByRole("link").map((l) => l.getAttribute("href")?.endsWith("/stacks/s-1/deploys/d-1"))).toEqual(waiting.waits_for === "deploy" ? [true] : []);
});
