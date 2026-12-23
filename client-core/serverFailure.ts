// The request id a 5xx envelope carries, which names the server's one log line for it.
const requestIDOf = (body: unknown): string | undefined => {
  const id = typeof body === "object" && body !== null ? (body as { request_id?: unknown }).request_id : undefined;
  return typeof id === "string" && id !== "" ? id : undefined;
};

const messageOf = (body: unknown): string | undefined => {
  const message = typeof body === "object" && body !== null ? (body as { message?: unknown }).message : undefined;
  return typeof message === "string" && message !== "" ? message : undefined;
};

// What a person reads for a 5xx or a 413: the server's own words when it sent some, else plain ones in place of a
// proxy's HTML page, with the reference an admin finds the log line by; undefined for any other answer.
export const serverFailureMessage = (status: number | undefined, body: unknown): string | undefined => {
  if (status === undefined || (status < 500 && status !== 413)) return undefined;
  const id = requestIDOf(body);
  const reference = id ? ` If it keeps happening, give your admin this reference: ${id}` : "";
  if (status === 500) return `Something went wrong on the server, so this didn't happen. Try again.${reference}`;
  const message = messageOf(body);
  if (message) return message + (reference ? `.${reference}` : "");
  if (status === 413) return "That's too large to send. Try a smaller file or less text.";
  return "The server can't be reached right now. Try again in a moment.";
};

// A refusal as a person reads it: "ticket 01a2… is done" names a row by an id they never see, on a screen that shows the ticket.
export const withoutIds = (message: string): string =>
  message.replace(/ ?(["'(]?)\b[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}\b(["')]?)/gi, (_, open: string, close: string) => (open && close ? "" : open + close));
