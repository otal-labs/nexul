import { render, screen, userEvent } from "@testing-library/react-native";

import { NotificationRow } from "@/components/inbox/NotificationRow";
import type { Notification } from "@/models/Notification";

const unread: Notification = {
  id: "n1",
  user_id: "u1",
  workspace_id: "ws-1",
  kind: "ticket.assigned",
  subject_type: "ticket",
  subject_id: "t-1",
  subject_title: "Write migrations",
  read: false,
  created_at: new Date().toISOString(),
};

describe("NotificationRow", () => {
  test("an unread row shows the unread marker", async () => {
    await render(<NotificationRow notification={unread} onPress={jest.fn()} onMarkRead={jest.fn()} onMarkUnread={jest.fn()} />);

    expect(screen.getByLabelText("Unread")).toBeTruthy();
    expect(screen.getByText("Write migrations")).toBeTruthy();
  });

  test("a read row shows no unread marker", async () => {
    await render(<NotificationRow notification={{ ...unread, read: true }} onPress={jest.fn()} onMarkRead={jest.fn()} onMarkUnread={jest.fn()} />);

    expect(screen.queryByLabelText("Unread")).toBeNull();
  });

  test("pressing the row reports the notification", async () => {
    const onPress = jest.fn();
    await render(<NotificationRow notification={unread} onPress={onPress} onMarkRead={jest.fn()} onMarkUnread={jest.fn()} />);

    await userEvent.setup().press(screen.getByRole("button", { name: /Write migrations/ }));

    expect(onPress).toHaveBeenCalledWith(unread);
  });

  test.each([
    ["doc.questions_asked", "New questions on Spec", "New questions"],
    ["doc.questions_answered", "Questions answered on Spec", "Questions answered"],
    ["doc.change_proposed", "Change requested on Spec", "Change requested"],
    ["doc.change_decided", "Change accepted on Spec", "Change decided"],
  ] as const)("a %s notice labels itself", async (kind, title, label) => {
    await render(<NotificationRow notification={{ ...unread, kind, subject_type: "doc", subject_title: title }} onPress={jest.fn()} onMarkRead={jest.fn()} onMarkUnread={jest.fn()} />);

    expect(screen.getByText(title)).toBeTruthy();
    expect(screen.getByText(label)).toBeTruthy();
  });

  test.each([
    ["meeting.invited", "Invited to a meeting"],
    ["meeting.cancelled", "Meeting cancelled"],
    ["meeting.reminder", "Meeting starting soon"],
  ] as const)("a %s notice labels itself", async (kind, label) => {
    await render(<NotificationRow notification={{ ...unread, kind, subject_type: "meeting", subject_title: "Sprint planning" }} onPress={jest.fn()} onMarkRead={jest.fn()} onMarkUnread={jest.fn()} />);

    expect(screen.getByText(label)).toBeTruthy();
  });
});
