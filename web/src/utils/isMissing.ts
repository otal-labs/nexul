import type { AxiosError } from "axios";

// The server answers 403 or 404 for a record the viewer can't open: deleted, or no longer theirs to see.
export const isMissing = (error: unknown) => [403, 404].includes((error as AxiosError | null | undefined)?.response?.status ?? 0);
