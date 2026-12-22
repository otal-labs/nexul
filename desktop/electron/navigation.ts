// Only the launcher, the active instance origin, or github.com (AU1's OAuth dance) may load here.
import path from "node:path";
import { fileURLToPath } from "node:url";

const OAUTH_ORIGINS = new Set(["https://github.com"]);

export function isAllowedNavigation(
  targetUrl: string,
  currentUrl: string,
  activeOrigin: string | null,
): boolean {
  let target: URL;
  try {
    target = new URL(targetUrl);
  } catch {
    return false;
  }
  if (target.protocol === "file:") return currentUrl.startsWith("file:");
  if (activeOrigin !== null && target.origin === activeOrigin) return true;
  // A sign-in page a redirect led to goes on by its own links and forms.
  if (target.origin === originOf(currentUrl)) return isTrustedScheme(target, activeOrigin);
  return OAUTH_ORIGINS.has(target.origin);
}

export function originOf(url: string): string | null {
  return URL.canParse(url) ? new URL(url).origin : null;
}

// Anyone on the network can forge an http page, so one loads only for a server the person added over http themselves.
function isTrustedScheme(target: URL, activeOrigin: string | null): boolean {
  if (target.protocol === "https:") return true;
  return target.protocol === "http:" && activeOrigin !== null && activeOrigin.startsWith("http:");
}

// A sign-in through Google, Discord or a company's provider leaves the server by redirect, so any https address may load that way.
export function isAllowedRedirect(targetUrl: string, activeOrigin: string | null): boolean {
  if (!URL.canParse(targetUrl)) return false;
  const target = new URL(targetUrl);
  return target.origin === activeOrigin || isTrustedScheme(target, activeOrigin);
}

export function isLauncher(url: string | undefined, launcherPath: string): boolean {
  if (url === undefined || !url.startsWith("file:") || !URL.canParse(url)) return false;
  return path.relative(launcherPath, fileURLToPath(url)) === "";
}
