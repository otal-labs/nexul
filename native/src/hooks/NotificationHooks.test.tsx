import { unreadBadge } from "@/hooks/NotificationHooks";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn() } }));

describe("unreadBadge", () => {
  test("hides the badge when there is nothing unread", () => {
    expect(unreadBadge(0)).toBeUndefined();
    expect(unreadBadge(undefined)).toBeUndefined();
  });
});
