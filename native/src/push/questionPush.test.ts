import * as Notifications from "expo-notifications";

import type { QuestionItem } from "@nexul/client-core/question";

import { ApiError } from "@/api/errors";
import { api } from "@/api/client";
import { queryClient } from "@/lib/queryClient";
import { buttonQuestion } from "@/models/Trail";
import { handleQuestionTask } from "@/push/questionPush";

jest.mock("expo-notifications", () => ({
  setNotificationCategoryAsync: jest.fn(async () => null),
  deleteNotificationCategoryAsync: jest.fn(async () => true),
  scheduleNotificationAsync: jest.fn(async () => "id"),
  dismissNotificationAsync: jest.fn(async () => undefined),
}));

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn() } }));

const option = (label: string) => ({ label });
const item = (extra: Partial<QuestionItem> = {}): QuestionItem => ({ id: "q1", text: "Ship it?", options: [option("Staging first"), option("Production")], ...extra });
const question = (questions: QuestionItem[]) => ({ request_id: "r", questions, asked_at: "" });

const notice = { id: "n1", kind: "play.run_waiting", subject_type: "ticket", subject_id: "t1", subject_title: "Fix with AI needs your answer on Fix login" };
const run = { id: "run-1", starter_id: "u1", state: "waiting", question: question([item()]) };

// What the server answers, by path, for a push about notice n1.
const serve = (runs: object[] = [run], notices: object[] = [notice]) =>
  jest.mocked(api.get).mockImplementation(async (path: string) => {
    if (path === "/api/notifications") return notices;
    if (path === "/api/auth/me") return { user: { id: "u1" } };
    return runs;
  });

// A push as the task gets it from native code: the push's data as JSON in dataString.
const pushPayload = { messageId: "msg-1", data: { dataString: JSON.stringify({ notification_id: "n1", host: "https://example.com" }) } };

// A button pressed while the app was away, as native code hands it to the task.
const actionPayload = (action: string, trigger: object | null = null) => ({
  actionIdentifier: action,
  notification: {
    request: {
      identifier: `msg-${action}`,
      trigger,
      content: {
        title: notice.subject_title,
        dataString: JSON.stringify({ notification_id: "n1", trail_id: "run-1", request_id: "r", question_id: "q1", values: JSON.stringify(["staging", "Production"]) }),
      },
    },
  },
});

describe("buttonQuestion", () => {
  test.each([
    ["free text, no options", [item({ options: [] })]],
    ["more options than Android shows", [item({ options: ["a", "b", "c", "d"].map(option) })]],
    ["several picks", [item({ multi_select: true })]],
    ["two questions at once", [item(), item({ id: "q2" })]],
  ])("opens the card for %s", (_case, questions) => {
    expect(buttonQuestion({ question: question(questions) })).toBeNull();
  });

  test("gives buttons to one question with up to three options", () => {
    expect(buttonQuestion({ question: question([item({ options: ["a", "b", "c"].map(option) })]) })?.id).toBe("q1");
  });
});

describe("handleQuestionTask", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    queryClient.clear();
  });

  describe("a push arriving", () => {
    test.each([
      ["signed out", () => jest.mocked(api.get).mockRejectedValue(new ApiError(401, null, "signed out"))],
      ["only a teammate's run waits", () => serve([{ ...run, starter_id: "u2" }])],
      ["the question takes typed words", () => serve([{ ...run, question: question([item({ options: [] })]) }])],
      ["the notice is of another kind about the same ticket", () => serve([run], [{ ...notice, kind: "ticket.assigned" }])],
    ])("leaves the push as it came when %s", async (_case, arrange) => {
      arrange();

      await handleQuestionTask(pushPayload);

      expect(Notifications.scheduleNotificationAsync).not.toHaveBeenCalled();
    });

    test("replaces the push's notice with the question and one button per option", async () => {
      serve();

      await handleQuestionTask(pushPayload);

      expect(Notifications.setNotificationCategoryAsync).toHaveBeenCalledWith("play-question-run-1", [
        { identifier: "0", buttonTitle: "Staging first", options: { opensAppToForeground: false } },
        { identifier: "1", buttonTitle: "Production", options: { opensAppToForeground: false } },
      ]);
      expect(Notifications.scheduleNotificationAsync).toHaveBeenCalledWith(
        expect.objectContaining({
          identifier: "msg-1",
          content: expect.objectContaining({ title: notice.subject_title, body: "Ship it?", categoryIdentifier: "play-question-run-1" }),
        }),
      );
    });
  });

  describe("a button pressed", () => {
    const withoutQuestion = actionPayload("0");
    withoutQuestion.notification.request.content.dataString = JSON.stringify({ notification_id: "n1", trail_id: "run-1", values: JSON.stringify(["staging"]) });
    // A push carrying a category and data of its own must not answer with values it chose.
    test.each([
      ["a notice that came as a push", actionPayload("0", { type: "push", remoteMessage: {} })],
      ["a notice that names no question", withoutQuestion],
    ])("on %s answers nothing", async (_case, payload) => {
      jest.mocked(api.post).mockResolvedValue({});

      await handleQuestionTask(payload);

      expect(api.post).not.toHaveBeenCalled();
    });

    test("a refused answer turns the notice into a tap that opens the card", async () => {
      jest.mocked(api.post).mockRejectedValue(new ApiError(403, null, "refused"));

      await handleQuestionTask(actionPayload("0"));

      expect(Notifications.dismissNotificationAsync).not.toHaveBeenCalled();
      expect(Notifications.scheduleNotificationAsync).toHaveBeenCalledWith(
        expect.objectContaining({ identifier: "msg-0", content: expect.objectContaining({ data: { notification_id: "n1" } }) }),
      );
    });

    test("answers the run with that option's value and clears the notice and its buttons", async () => {
      jest.mocked(api.post).mockResolvedValue({});

      await handleQuestionTask(actionPayload("1"));

      expect(api.post).toHaveBeenCalledWith("/api/plays/runs/run-1/answer", { request_id: "r", answers: { q1: { selected: ["Production"] } } });
      expect(Notifications.dismissNotificationAsync).toHaveBeenCalledWith("msg-1");
      expect(Notifications.deleteNotificationCategoryAsync).toHaveBeenCalledWith("play-question-run-1");
    });

    test("a press handed over twice answers once", async () => {
      jest.mocked(api.post).mockResolvedValue({});
      const press = { ...actionPayload("0"), notification: { request: { ...actionPayload("0").notification.request, identifier: "msg-twice" } } };

      await handleQuestionTask(press);
      await handleQuestionTask(press);

      expect(api.post).toHaveBeenCalledTimes(1);
    });
  });
});
