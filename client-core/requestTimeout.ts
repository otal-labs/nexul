// Past the longest a handler holds a request open while it waits on a computer, a log search or a container (30s).
export const REQUEST_TIMEOUT_MS = 60_000;

// A file moves at the connection's speed, so only a transfer that has stopped outlasts this.
export const FILE_TRANSFER_TIMEOUT_MS = 15 * 60_000;

// The routes whose body or answer is a file: attachments both ways, an export zip to import, a project export, the
// audit proof and the instance logo.
const fileRoutes = [
  /^\/api\/attachments(\/|$)/,
  /^\/api\/imports\/uploads$/,
  /^\/api\/exports\/[^/]+\/download$/,
  /^\/api\/audit\/proof$/,
  /^\/api\/instance\/branding\/logo$/,
];

export const requestTimeoutMs = (path: string): number => {
  const route = path.split("?")[0] ?? path;
  return fileRoutes.some((pattern) => pattern.test(route)) ? FILE_TRANSFER_TIMEOUT_MS : REQUEST_TIMEOUT_MS;
};

// A write that timed out may or may not have landed, so the person checks before sending it again.
export const timedOutMessage = (method: string | undefined): string =>
  method?.toLowerCase() === "get"
    ? "The server didn't answer in time. Try again."
    : "The server didn't answer in time, so this may not have saved. Check, then try again.";
