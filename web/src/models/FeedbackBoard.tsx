import { z } from "zod";

import { FEEDBACK_BOARD_MAX_TITLE, FEEDBACK_BOARD_NEW_KEEP_DAYS, type FeedbackBoardView } from "@nexul/client-core/feedbackBoard";

export const FeedbackBoardFormSchema = z.object({
  public: z.boolean(),
  sign_in: z.boolean(),
  ship_mail: z.boolean(),
  keep_days: z.number(),
  title: z.string().trim().min(1, "Give the board a title").max(FEEDBACK_BOARD_MAX_TITLE, `At most ${FEEDBACK_BOARD_MAX_TITLE} characters`),
});

export type FeedbackBoardFormData = z.infer<typeof FeedbackBoardFormSchema>;

export const feedbackBoardValues = (view: FeedbackBoardView): FeedbackBoardFormData => ({
  public: view.board?.public ?? false,
  sign_in: view.board?.sign_in ?? false,
  ship_mail: view.board?.ship_mail ?? false,
  keep_days: view.board ? (view.board.keep_days ?? 0) : FEEDBACK_BOARD_NEW_KEEP_DAYS,
  title: view.board?.title ?? "",
});
