// @vitest-environment node
import { describe, expect, it } from "vitest";

import { joinOwner, repoHostName, repoLinks, splitOwner, type GitHost } from "@nexul/client-core/gitHosts";

const host: GitHost = { id: "h-1", key: "git.example.com:3000~gitea", kind: "gitea", address: "http://git.example.com:3000/gitea" };

describe("repoLinks", () => {
  it("opens GitHub for an owner with no host", () => {
    const links = repoLinks({ owner: "acme", repo: "widgets" }, [host]);
    expect(links.pull(3)).toBe("https://github.com/acme/widgets/pull/3");
    expect(links.branch("feature/x")).toBe("https://github.com/acme/widgets/tree/feature/x");
  });

  it("opens the connected host at its own address, never github.com", () => {
    const links = repoLinks({ owner: joinOwner("acme", host.key), repo: "widgets" }, [host]);
    expect(links.pullFiles(3)).toBe("http://git.example.com:3000/gitea/acme/widgets/pulls/3/files");
    expect(links.branch("feature/x")).toBe("http://git.example.com:3000/gitea/acme/widgets/src/branch/feature/x");
  });

  it("reads an unlisted host's address off its key", () => {
    expect(repoLinks({ owner: "acme@git.example.com~a", repo: "widgets" }).repo).toBe("https://git.example.com/a/acme/widgets");
    expect(repoLinks({ owner: "acme@git.example.com:80", repo: "widgets" }).repo).toBe("http://git.example.com:80/acme/widgets");
    expect(repoHostName("acme@git.example.com")).toBe("git.example.com");
    expect(splitOwner("acme")).toEqual({ account: "acme", host: "" });
  });
});
