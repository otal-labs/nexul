// The steps the server read from a Playwright trace zip (ADR 0285); the text is a test run's, never a member's.
export interface AttachmentTrace {
  steps: { title: string; error?: string }[];
  failed: number;
  truncated?: boolean;
}

export const isTraceName = (name: string): boolean => name.toLowerCase().endsWith(".zip");
