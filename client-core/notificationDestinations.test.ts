import { describe, expect, it } from "vitest";

import { deliveryOutcome, testOutcome, type DestinationDelivery } from "@nexul/client-core/notificationDestinations";

const send = (over: Partial<DestinationDelivery>): DestinationDelivery => ({
  id: "dl-1",
  destination_id: "nd-1",
  event: "deploy_failed",
  title: "",
  status: "pending",
  attempts: 0,
  http_status: 0,
  created_at: "2026-12-01T10:00:00Z",
  ...over,
});

describe("a send's outcome", () => {
  it.each([
    [send({}), "Queued"],
    [send({ attempts: 2, error: "timeout" }), "Retrying after 2 tries: timeout"],
    [send({ status: "failed", attempts: 1, error: "answered 500" }), "Failed: answered 500"],
    [send({ status: "failed", attempts: 5, error: "answered 500" }), "Gave up after 5 tries: answered 500"],
    [send({ status: "skipped", error: "its owner can't read the stack" }), "Not sent: its owner can't read the stack"],
    [send({ status: "sent", http_status: 204 }), "Sent, 204"],
  ])("%#: %s", (delivery, words) => expect(deliveryOutcome(delivery)).toBe(words));

  it("a refused test names the receiver's answer when it gave no error", () => {
    expect(testOutcome(send({ status: "failed", http_status: 403 }))).toBe("Test failed: answered 403");
    expect(testOutcome(send({ status: "sent", http_status: 200 }))).toBe("Test message sent");
  });
});
