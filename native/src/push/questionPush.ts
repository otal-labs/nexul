import * as Notifications from "expo-notifications";

import { optionValue, type QuestionItem } from "@nexul/client-core/question";
import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { NotificationKind, type Notification } from "@/models/Notification";
import type { PlayType } from "@/models/Play";
import type { Trail } from "@/models/Trail";
import type { MeResponse } from "@/models/User";

// Android shows three actions on a notification; a question needing more, or typed words, opens the card instead.
const MAX_ACTIONS = 3;

// What a question's notice carries, so a button answers without reading anything again; values is JSON because a
// notification's data can reach the task as a native bundle, which drops arrays.
interface QuestionPushData {
  notification_id: string;
  trail_id: string;
  question_id: string;
  values: string;
}

// One single-choice question with one to three options becomes buttons; anything else stays the tap that opens the card.
export const buttonQuestion = (trail: Pick<Trail, "question">): QuestionItem | null => {
  const items = trail.question?.questions ?? [];
  const item = items[0];
  if (items.length !== 1 || !item || item.multi_select) return null;
  if (item.options.length === 0 || item.options.length > MAX_ACTIONS) return null;
  return item;
};

const categoryFor = (trailId: string) => `play-question-${trailId}`;

// A notification's data as JS sees it, or as the task gets it straight from native code: JSON in dataString.
const contentData = (content: { data?: unknown; dataString?: unknown }): Record<string, unknown> => {
  if (typeof content.dataString === "string") return JSON.parse(content.dataString) as Record<string, unknown>;
  return (content.data ?? {}) as Record<string, unknown>;
};

// The viewer's own newest run on the notice's target still waiting on an unanswered question; the notice goes to its starter alone.
const waitingRun = async (notificationId: string): Promise<{ notification: Notification; trail: Trail } | null> => {
  const notifications = await api.get<Notification[]>("/api/notifications");
  const notification = notifications.find((n) => n.id === notificationId);
  if (notification?.kind !== NotificationKind.PlayRunWaiting) return null;
  const [runs, me] = await Promise.all([
    api.get<Trail[]>(`/api/plays/runs?target_type=${notification.subject_type as PlayType}&target_id=${notification.subject_id}&steps=last`),
    api.get<MeResponse>("/api/auth/me"),
  ]);
  const trail = runs.find((run) => run.starter_id === me.user.id && run.state === "waiting" && run.question && !run.question.answer);
  return trail ? { notification, trail } : null;
};

// Replaces the push's own notice, under its identifier, with the question and a button per option; any other notice,
// or a lookup that fails, leaves the push as it came, a tap that opens the card.
export const presentQuestion = async (notificationId: string, identifier: string | undefined): Promise<void> => {
  const found = await waitingRun(notificationId);
  const item = found && buttonQuestion(found.trail);
  if (!found || !item) return;
  const category = categoryFor(found.trail.id);
  await Notifications.setNotificationCategoryAsync(
    category,
    item.options.map((option, index) => ({ identifier: String(index), buttonTitle: option.label, options: { opensAppToForeground: false } })),
  );
  const data: QuestionPushData = {
    notification_id: notificationId,
    trail_id: found.trail.id,
    question_id: item.id,
    values: JSON.stringify(item.options.map(optionValue)),
  };
  await Notifications.scheduleNotificationAsync({
    ...(identifier && { identifier }),
    content: { title: found.notification.subject_title, body: item.text, data: { ...data }, categoryIdentifier: category },
    trigger: null,
  });
};

const postAnswer = requires("plays:write", (trailId: string, questionId: string, value: string) =>
  api.post<Trail>(`/api/plays/runs/${trailId}/answer`, { answers: { [questionId]: { selected: [value] } } }),
);

// An action delivered twice in one process (the task, then the app's listener on launch) answers once.
const answered = new Set<string>();

type ActionResponse = Pick<Notifications.NotificationResponse, "actionIdentifier"> & {
  notification: { request: { identifier: string; content: { title?: string | null; data?: unknown; dataString?: unknown } } };
};

// A button answers the run where it stands; a refused or failed answer turns the notice into a tap that opens the card.
// False when the response is no question button, so the caller opens it as a tap.
export const answerFromAction = async (response: ActionResponse): Promise<boolean> => {
  const { request } = response.notification;
  const data = contentData(request.content) as Partial<QuestionPushData>;
  const value = (JSON.parse(data.values ?? "[]") as string[])[Number(response.actionIdentifier)];
  if (!data.trail_id || !data.question_id || value === undefined) return false;
  const key = `${request.identifier}:${response.actionIdentifier}`;
  if (answered.has(key)) return true;
  answered.add(key);
  void Notifications.deleteNotificationCategoryAsync(categoryFor(data.trail_id));
  try {
    await postAnswer(data.trail_id, data.question_id, value);
    await Notifications.dismissNotificationAsync(request.identifier);
  } catch {
    await Notifications.scheduleNotificationAsync({
      identifier: request.identifier,
      content: { title: request.content.title ?? "", body: "Your answer didn't send. Open it to answer.", data: { notification_id: data.notification_id } },
      trigger: null,
    });
  }
  return true;
};

// The task's payload: a button pressed while the app was away, or a push as it arrived, its data JSON in dataString.
type TaskPayload = ActionResponse | { messageId?: string; data?: { dataString?: string; tag?: string } };

// Never throws: a push the task can't handle stays the notice it came as.
export const handleQuestionTask = async (payload: TaskPayload): Promise<void> => {
  try {
    if ("actionIdentifier" in payload) return void (await answerFromAction(payload));
    const notificationId = contentData(payload.data ?? {}).notification_id;
    if (typeof notificationId !== "string") return;
    await presentQuestion(notificationId, payload.data?.tag ?? payload.messageId);
  } catch (error) {
    console.warn("push: question task failed", error);
  }
};
