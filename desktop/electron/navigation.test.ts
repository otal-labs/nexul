// @vitest-environment node
import { describe, expect, it } from "vitest";

import { isAllowedNavigation, isAllowedRedirect, isLauncher } from "./navigation";

const INSTANCE = "https://deploy.example.com";
const FILE_URL = "file:///home/dev/dist/index.html";

describe("isAllowedNavigation", () => {
  describe("while on the launcher (file:)", () => {
    it("allows staying on the launcher", () => {
      expect(isAllowedNavigation(FILE_URL, FILE_URL, null)).toBe(true);
    });

    it("allows navigating to the active instance origin", () => {
      expect(isAllowedNavigation(`${INSTANCE}/`, FILE_URL, INSTANCE)).toBe(true);
    });

    it("allows the GitHub OAuth dance", () => {
      expect(
        isAllowedNavigation("https://github.com/login/oauth/authorize?client_id=x", FILE_URL, INSTANCE),
      ).toBe(true);
    });

    it("blocks arbitrary external origins", () => {
      expect(isAllowedNavigation("https://evil.example/phish", FILE_URL, INSTANCE)).toBe(false);
    });

    it("blocks javascript: and about: URLs", () => {
      expect(isAllowedNavigation("javascript:alert(1)", FILE_URL, INSTANCE)).toBe(false);
      expect(isAllowedNavigation("about:blank", FILE_URL, INSTANCE)).toBe(false);
    });
  });

  describe("while connected to an instance", () => {
    const current = `${INSTANCE}/tickets`;

    it("allows same-origin SPA navigation", () => {
      expect(isAllowedNavigation(`${INSTANCE}/login`, current, INSTANCE)).toBe(true);
      expect(isAllowedNavigation(`${INSTANCE}/auth/github`, current, INSTANCE)).toBe(true);
    });

    it("allows the GitHub OAuth dance and its redirect back", () => {
      expect(isAllowedNavigation("https://github.com/login/oauth/authorize", current, INSTANCE)).toBe(true);
      expect(isAllowedNavigation(`${INSTANCE}/auth/callback?code=x`, current, INSTANCE)).toBe(true);
    });

    it("lets a sign-in page a redirect led to go on within its own https origin alone", () => {
      const provider = "https://login.example.com/authorize";
      expect(isAllowedNavigation("https://login.example.com/password", provider, INSTANCE)).toBe(true);
      expect(isAllowedNavigation("https://other.example.com/password", provider, INSTANCE)).toBe(false);
      expect(isAllowedNavigation("http://login.example.com/password", "http://login.example.com/", INSTANCE)).toBe(false);
    });

    it("blocks file: URLs — nothing may escape the instance to local disk", () => {
      expect(isAllowedNavigation("file:///etc/passwd", current, INSTANCE)).toBe(false);
    });

    it("blocks a different http origin even when github paths are similar", () => {
      expect(isAllowedNavigation("https://githubusercontent.com/x", current, INSTANCE)).toBe(false);
    });

    it("allows github.com over https on its own port alone", () => {
      expect(isAllowedNavigation("http://github.com/login", current, INSTANCE)).toBe(false);
      expect(isAllowedNavigation("https://github.com:8443/login", current, INSTANCE)).toBe(false);
    });

    it("blocks any other origin", () => {
      expect(isAllowedNavigation("https://attacker.example", current, INSTANCE)).toBe(false);
      expect(isAllowedNavigation("http://localhost:9000", current, INSTANCE)).toBe(false);
    });
  });

  describe("with no active instance", () => {
    it("still allows the launcher and github, blocks everything else", () => {
      expect(isAllowedNavigation(FILE_URL, FILE_URL, null)).toBe(true);
      expect(isAllowedNavigation("https://github.com/login", FILE_URL, null)).toBe(true);
      expect(isAllowedNavigation("https://random.example", FILE_URL, null)).toBe(false);
    });
  });

  it("rejects unparseable target URLs", () => {
    expect(isAllowedNavigation("", FILE_URL, null)).toBe(false);
    expect(isAllowedNavigation("not a url", FILE_URL, null)).toBe(false);
  });
});

describe("isAllowedRedirect", () => {
  it.each([
    ["back to an instance served over http", "http://10.0.0.5:5123/login", "http://10.0.0.5:5123", true],
    ["to a company's sign-in", "https://login.example.com/authorize", INSTANCE, true],
    ["to another http page", "http://github.com/login", INSTANCE, false],
    ["from a server added over http to its other port", "http://10.0.0.5:8080/", "http://10.0.0.5", true],
    ["with no server picked, to an http page", "http://10.0.0.5:8080/", null, false],
    ["to a local file", "file:///etc/passwd", "http://10.0.0.5", false],
    ["to no address", "", INSTANCE, false],
  ])("%s", (_, target, active, allowed) => {
    expect(isAllowedRedirect(target, active)).toBe(allowed);
  });
});

describe("isLauncher", () => {
  const launcher = "/opt/Nexul Beta/dist/index.html";

  it("knows its own page however the address spells it", () => {
    expect(isLauncher("file:///opt/Nexul%20Beta/dist/index.html", launcher)).toBe(true);
    expect(isLauncher("file:///opt/Nexul%20Beta/dist/index.html#top", launcher)).toBe(true);
  });

  it("refuses any other page and a frame that is gone", () => {
    expect(isLauncher("file:///opt/Nexul%20Beta/dist/other.html", launcher)).toBe(false);
    expect(isLauncher(`${INSTANCE}/opt/Nexul%20Beta/dist/index.html`, launcher)).toBe(false);
    expect(isLauncher(undefined, launcher)).toBe(false);
  });
});
