import * as Notifications from "expo-notifications";
import * as TaskManager from "expo-task-manager";

import { handleQuestionTask } from "@/push/questionPush";

const QUESTION_PUSH_TASK = "nexul-question-push";

// Defined at module scope and imported by the entry before the router: a push can start the app with no screen mounted.
TaskManager.defineTask(QUESTION_PUSH_TASK, ({ data }) => handleQuestionTask(data as Parameters<typeof handleQuestionTask>[0]));

export const registerQuestionPushTask = () => Notifications.registerTaskAsync(QUESTION_PUSH_TASK);
