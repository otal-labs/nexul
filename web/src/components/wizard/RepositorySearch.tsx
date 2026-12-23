import { useState } from "react";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ConnectGitHubPrompt } from "@/components/github/ConnectGitHubPrompt";
import { RepositorySearchField, type RepositorySearchProps } from "@/components/wizard/RepositorySearchField";
import { RepositorySourceSelect } from "@/components/wizard/RepositorySourceSelect";
import { useFetchGitHosts } from "@/hooks/GitHostHooks";
import { useFetchGitHubLink } from "@/hooks/GitHubLinkHooks";

// GitHub's repositories list only through the person's own sign-in, so without one that search is a Connect GitHub
// prompt; a git host the workspace connected lists through its own account, whoever asks. A new service starts from
// GitHub's templates alone.
export const RepositorySearch = (props: RepositorySearchProps) => {
  const { data: link, error, isPending } = useFetchGitHubLink();
  const { data: connected = [] } = useFetchGitHosts();
  const hosts = props.templatesOnly ? [] : connected;
  const [picked, setPicked] = useState<string>();
  const missing = link && link.state !== "connected" ? link.state : undefined;
  // Someone without GitHub starts on the first host that works for them.
  const source = picked ?? (missing ? hosts[0]?.key : undefined) ?? "";
  const github = source === "";

  return (
    <div className="space-y-4">
      {hosts.length > 0 && <RepositorySourceSelect hosts={hosts} value={source} onChange={setPicked} />}
      {github && isPending && <LoadingDisplay />}
      {github && error && <ErrorDisplay error={error} title="Couldn't check your GitHub connection." />}
      {github && missing && <ConnectGitHubPrompt state={missing} />}
      {(!github || link?.state === "connected") && <RepositorySearchField key={source} {...props} host={source} />}
    </div>
  );
};
