import { serverFailureMessage, withoutIds } from "@nexul/client-core/serverFailure";

export interface ApiErrorBody {
  message: string;
  code: string;
  errors?: Record<string, string[]>;
}

export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly body: unknown,
    message: string,
  ) {
    super(message);
    this.name = "ApiError";
  }
}

// A request the server held past its deadline; its message is the sentence the person reads.
export class RequestTimedOut extends Error {
  override name = "RequestTimedOut";
}

// A 403 is the server refusing an item the viewer can't see; to the viewer it is as missing as a 404.
export const isNotFound = (error: unknown): boolean =>
  error instanceof ApiError && (error.status === 404 || error.status === 403);

const isErrorBody = (body: unknown): body is ApiErrorBody =>
  typeof body === "object" && body !== null && typeof (body as ApiErrorBody).message === "string";

export const errorMessage = (error: unknown): string => {
  const failure = error instanceof ApiError ? serverFailureMessage(error.status, error.body) : undefined;
  if (failure) return failure;
  if (error instanceof ApiError && isErrorBody(error.body)) {
    const firstField = error.body.errors ? Object.values(error.body.errors)[0]?.[0] : undefined;
    return withoutIds(firstField || error.body.message);
  }
  if (error instanceof Error && error.message) return error.message;
  return "Something went wrong";
};

// A pressed run whose person has no computer with the project asks where to run it, which the phone can't pick (ADR 0165).
export const isNeedsLocation = (error: unknown): boolean =>
  error instanceof ApiError && (error.body as { details?: { reason?: unknown } } | null)?.details?.reason === "needs_location";
