import { z } from "zod";

import { FEEDBACK_BOARD_MAX_TITLE, type FeedbackBoardView } from "@nexul/client-core/feedbackBoard";

export const FeedbackBoardFormSchema = z.object({
  public: z.boolean(),
  title: z.string().trim().min(1, "Give the board a title").max(FEEDBACK_BOARD_MAX_TITLE, `At most ${FEEDBACK_BOARD_MAX_TITLE} characters`),
});

export type FeedbackBoardFormData = z.infer<typeof FeedbackBoardFormSchema>;

export const feedbackBoardValues = (view: FeedbackBoardView): FeedbackBoardFormData => ({
  public: view.board?.public ?? false,
  title: view.board?.title ?? "",
});
