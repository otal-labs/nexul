import { z } from "zod";

const ScreenshotShape = z.object({ id: z.string(), name: z.string() });

// The bug template's sections; screenshots and Playwright trace zips are ticket attachments uploaded while the dialog is open.
export const TestFailFormSchema = z.object({
  steps: z.string(),
  expected: z.string(),
  actual: z.string().trim().min(1, "Say what went wrong"),
  screenshots: z.array(ScreenshotShape),
  traces: z.array(ScreenshotShape),
});

export type TestFailFormData = z.infer<typeof TestFailFormSchema>;

export const emptyTestFailForm = (): TestFailFormData => ({ steps: "", expected: "", actual: "", screenshots: [], traces: [] });
