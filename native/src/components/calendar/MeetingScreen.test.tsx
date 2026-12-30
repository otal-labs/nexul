import { QueryClient, QueryClientProvider, notifyManager } from "@tanstack/react-query";
import { act, render, screen, userEvent, waitFor } from "@testing-library/react-native";
import { Linking } from "react-native";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { MeetingScreen } from "@/components/calendar/MeetingScreen";
import { dispatch } from "@/hooks/useLiveEvents";
import { useWorkspaceStore } from "@/stores/workspaceStore";

// The markdown view is native and draws nothing under jest, so the notes read as their source.
jest.mock("@/components/chat/MessageBody", () => {
  const { Text } = jest.requireActual("react-native");
  return { MessageBody: ({ body }: { body: string }) => <Text>{body}</Text> };
});
jest.mock("@/api/client", () => ({ api: { get: jest.fn(), put: jest.fn() } }));

let mockParams: Record<string, string> = { id: "m-1" };
const mockReplace = jest.fn();
jest.mock("expo-router", () => ({ useLocalSearchParams: () => mockParams, useRouter: () => ({ push: jest.fn(), replace: mockReplace }) }));

notifyManager.setScheduler((callback) => callback());

const people = [
  { user_id: "me", login: "oscar", display_name: "Oscar", avatar_url: "" },
  { user_id: "ana", login: "ana", display_name: "Ana", avatar_url: "" },
  { user_id: "bo", login: "bo", display_name: "Bo", avatar_url: "" },
  { user_id: "cy", login: "cy", display_name: "Cy", avatar_url: "" },
];

const meeting = (extra: object = {}) => ({
  id: "m-1", workspace_id: "ws-1", organiser_id: "ana", title: "Sprint planning", notes: "Bring the estimates.",
  starts_at: "2026-10-28T09:00:00Z", ends_at: "2026-10-28T10:00:00Z", timezone: "UTC", voice_channel_id: "", link: "",
  repeats: "weekly", remind_minutes: 10, created_at: "", updated_at: "",
  invitees: [{ user_id: "me", reply: "pending" }, { user_id: "bo", reply: "accepted" }, { user_id: "cy", reply: "declined" }],
  ...extra,
});

let current: ReturnType<typeof meeting>;

const serve = (path: string) => {
  if (path === "/api/auth/me") return Promise.resolve({ user: { id: "me", login: "oscar", name: "Oscar" } });
  if (path === "/api/meetings/m-1") return Promise.resolve(current);
  if (path === "/api/workspaces/ws-1/people") return Promise.resolve({ people });
  if (path === "/api/chat/conversations?workspace_id=ws-1") return Promise.resolve([{ id: "vc-1", workspace_id: "ws-1", kind: "voice_channel", name: "Standup room" }]);
  return Promise.reject(new Error(`unexpected GET ${path}`));
};

const renderScreen = async () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await render(
    <QueryClientProvider client={client}>
      <MeetingScreen />
    </QueryClientProvider>,
  );
  return client;
};

beforeEach(() => {
  mockParams = { id: "m-1" };
  current = meeting();
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  jest.mocked(api.get).mockReset().mockImplementation(serve);
  jest.mocked(api.put).mockReset();
  mockReplace.mockReset();
});

describe("MeetingScreen", () => {
  test("a meeting the viewer can't read shows its not-found message", async () => {
    jest.mocked(api.get).mockImplementation((path: string) => (path === "/api/meetings/m-1" ? Promise.reject(new ApiError(404, null, "gone")) : serve(path)));
    await renderScreen();

    expect(await screen.findByText("This meeting doesn't exist, or you're not in it.")).toBeTruthy();
  });

  test("shows the title, repeat, organiser, notes and what each invitee replied", async () => {
    await renderScreen();

    expect(await screen.findByText("Sprint planning")).toBeTruthy();
    expect(screen.getByText("Weekly")).toBeTruthy();
    expect(screen.getByText("Bring the estimates.")).toBeTruthy();
    expect(await screen.findByText("Ana")).toBeTruthy();
    expect(screen.getByText("1 of 3 accepted")).toBeTruthy();
    expect(["Bo, Accepted", "Oscar, No reply", "Cy, Declined"].map((name) => screen.getByLabelText(name))).toHaveLength(3);
  });

  test("a link meeting opens the link in the browser", async () => {
    current = meeting({ link: "https://meet.example.com/abc" });
    const open = jest.spyOn(Linking, "openURL").mockResolvedValue(true);
    await renderScreen();

    await userEvent.setup().press(await screen.findByRole("link", { name: "Open meet.example.com" }));

    expect(open).toHaveBeenCalledWith("https://meet.example.com/abc");
  });

  test.each([["vc-1", "Standup room"], ["vc-gone", "A voice channel you can't see"]])("a meeting in voice channel %s says %s", async (voice_channel_id, words) => {
    current = meeting({ voice_channel_id });
    await renderScreen();

    expect(await screen.findByText(new RegExp(words))).toBeTruthy();
  });

  test("Accept sends the reply and the screen then shows it as the current one", async () => {
    jest.mocked(api.put).mockResolvedValue(meeting({ invitees: [{ user_id: "me", reply: "accepted" }, { user_id: "bo", reply: "accepted" }, { user_id: "cy", reply: "declined" }] }));
    await renderScreen();
    expect(await screen.findByText("You haven't replied")).toBeTruthy();

    await userEvent.setup().press(screen.getByRole("button", { name: "Accept" }));

    expect(api.put).toHaveBeenCalledWith("/api/meetings/m-1/reply", { reply: "accepted" });
    expect(await screen.findByText("You accepted")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Accept" }).props.accessibilityState).toMatchObject({ selected: true });
  });

  test("a reply shows on the tap, before the server has answered", async () => {
    jest.mocked(api.put).mockReturnValue(new Promise(() => undefined));
    await renderScreen();
    await screen.findByText("You haven't replied");

    await userEvent.setup().press(screen.getByRole("button", { name: "Accept" }));

    expect(await screen.findByText("You accepted")).toBeTruthy();
    expect(screen.getByLabelText("Oscar, Accepted")).toBeTruthy();
  });

  test("Decline sends the decline, and a refused reply shows its error and keeps the old answer", async () => {
    jest.mocked(api.put).mockRejectedValue(new ApiError(409, { message: "Try again later", code: "CONFLICT" }, "failed"));
    await renderScreen();
    await screen.findByText("You haven't replied");

    await userEvent.setup().press(screen.getByRole("button", { name: "Decline" }));

    expect(api.put).toHaveBeenCalledWith("/api/meetings/m-1/reply", { reply: "declined" });
    expect(await screen.findByText("Try again later")).toBeTruthy();
    expect(screen.getByText("You haven't replied")).toBeTruthy();
  });

  test("the answer already given is not sent again", async () => {
    current = meeting({ invitees: [{ user_id: "me", reply: "declined" }] });
    await renderScreen();
    await screen.findByText("You declined");

    await userEvent.setup().press(screen.getByRole("button", { name: "Decline" }));

    expect(api.put).not.toHaveBeenCalled();
  });

  test("the organiser, who isn't invited, gets no reply buttons", async () => {
    current = meeting({ invitees: [{ user_id: "bo", reply: "accepted" }] });
    await renderScreen();
    await screen.findByText("Sprint planning");
    await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/auth/me"));

    expect(screen.queryByRole("button", { name: "Accept" })).toBeNull();
  });

  test("a cancelled meeting says so and takes no reply", async () => {
    current = meeting({ cancelled_at: "2026-10-27T08:00:00Z" });
    await renderScreen();

    expect(await screen.findByText("Cancelled")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Accept" })).toBeNull();
  });

  describe("call notes", () => {
    const once = { repeats: "none", call_notes: "Ship on **Friday**.", call_notes_at: "2026-10-28T10:05:00Z" };

    test("a save made after someone else's shows their notes, keeps the draft, and the next save goes over theirs", async () => {
      current = meeting(once);
      const theirs = meeting({ ...once, call_notes: "Ship on Monday.", call_notes_at: "2026-10-28T10:07:00Z" });
      jest.mocked(api.put).mockRejectedValueOnce(new ApiError(409, { message: "conflict", details: theirs }, "failed"));
      await renderScreen();
      const user = userEvent.setup();
      await user.press(await screen.findByRole("button", { name: "Edit notes" }));
      await user.clear(screen.getByLabelText("What the call decided"));
      await user.type(screen.getByLabelText("What the call decided"), "Ship on Tuesday.");

      await user.press(screen.getByRole("button", { name: "Save notes" }));

      expect(await screen.findByText("Someone saved these notes while you were writing")).toBeTruthy();
      expect(screen.getByText("Ship on Monday.")).toBeTruthy();
      expect(screen.getByLabelText("What the call decided").props.value).toBe("Ship on Tuesday.");
      jest.mocked(api.put).mockResolvedValueOnce({ ...theirs, call_notes: "Ship on Tuesday.", call_notes_at: "2026-10-28T10:09:00Z" });
      await user.press(screen.getByRole("button", { name: "Save notes" }));
      expect(api.put).toHaveBeenLastCalledWith("/api/meetings/m-1/call-notes", { call_notes: "Ship on Tuesday.", call_notes_at: "2026-10-28T10:07:00Z" });
      expect(await screen.findByText("Ship on Tuesday.")).toBeTruthy();
    });

    test("a repeating meeting opened without its occurrence, as from the inbox, offers no notes", async () => {
      await renderScreen();
      await screen.findByText("Sprint planning");

      expect(screen.queryByText("Call notes", { exact: false })).toBeNull();
      expect(screen.queryByRole("button", { name: "Write notes" })).toBeNull();
    });

    test("an occurrence that hasn't started takes no notes; a started one saves onto it and the screen moves there", async () => {
      mockParams = { id: "m-1", at: "2099-01-07T09:00:00Z" };
      await renderScreen();
      await screen.findByText("Sprint planning");
      expect(screen.queryByText("Call notes", { exact: false })).toBeNull();

      mockParams = { id: "m-1", at: "2026-10-28T09:00:00Z" };
      jest.mocked(api.put).mockResolvedValue(meeting({ id: "m-2", series_id: "m-1", repeats: "none", call_notes: "Estimates in." }));
      await renderScreen();
      const user = userEvent.setup();
      await user.press(await screen.findByRole("button", { name: "Write notes" }));
      await user.type(screen.getByLabelText("What the call decided"), "Estimates in.");
      await user.press(screen.getByRole("button", { name: "Save notes" }));

      expect(api.put).toHaveBeenCalledWith("/api/meetings/m-1/call-notes", { call_notes: "Estimates in.", slot: "2026-10-28T09:00:00Z" });
      await waitFor(() => expect(mockReplace).toHaveBeenCalledWith({ pathname: "/more/calendar/[id]", params: { id: "m-2" } }));
    });

    test("notes someone saves elsewhere show on the open meeting", async () => {
      current = meeting(once);
      const client = await renderScreen();
      expect(await screen.findByText("Ship on **Friday**.")).toBeTruthy();

      current = meeting({ ...once, call_notes: "Moved to next week." });
      await act(async () => {
        dispatch(client)({ topic: "meeting.call_notes_saved", type: "event", payload: { meeting: { id: "m-1", workspace_id: "ws-1" }, actor_id: "bo", user_ids: ["me"] } });
      });

      expect(await screen.findByText("Moved to next week.")).toBeTruthy();
    });
  });
});
