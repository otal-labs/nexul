import { SearchIcon } from "lucide-react";
import { useState, type ReactNode } from "react";

import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { ConnectGitHubPrompt } from "@/components/github/ConnectGitHubPrompt";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Spinner } from "@/components/ui/spinner";
import { RepositoryInstallHint } from "@/components/wizard/RepositoryInstallHint";
import { RepositoryRow } from "@/components/wizard/RepositoryRow";
import { useSearchRepositories } from "@/hooks/RepositoryHooks";
import { githubLinkRefusal } from "@/models/GitHubLink";
import { REPOSITORY_SEARCH_MIN_LENGTH, type Repo } from "@/models/Repository";

export interface RepositorySearchProps {
  onSelect: (repo: Repo) => void;
  // Full names of repositories already taken elsewhere, left out of the results.
  exclude?: string[] | undefined;
  // The full name of the repository being scanned, shown as busy; two git hosts may give theirs one id.
  busyName?: string | undefined;
  // Tells apart two searches on one page.
  label?: string;
  // The picked repository's row, opened in place of its plain one.
  openRow?: { name: string; row: ReactNode } | undefined;
  // Lists only repositories a new one can be made from, which GitHub alone has.
  templatesOnly?: boolean;
  // Offers a typed owner/name the list doesn't have, such as someone's public repository.
  onName?: (fullName: string) => void;
}

interface RepositorySearchFieldProps extends RepositorySearchProps {
  // The connected git host to search, "" for GitHub.
  host: string;
}

// A search lists this many matches and grows by as many on "Show more".
const RESULT_WINDOW = 10;

const fullName = /^[\w.-]+\/[\w.-]+$/;

// Nothing loads until enough letters are typed: an installation can grant thousands of repositories.
export const RepositorySearchField = ({ onSelect, exclude, busyName, label = "Search repositories", openRow, templatesOnly, onName, host }: RepositorySearchFieldProps) => {
  const [text, setText] = useState("");
  const [more, setMore] = useState({ q: "", shown: RESULT_WINDOW });
  const q = text.trim();
  const typed = q.length;
  const searching = typed >= REPOSITORY_SEARCH_MIN_LENGTH;
  const { data, isFetching, error } = useSearchRepositories(text, host);
  const matches = searching ? data?.filter((r) => !exclude?.includes(r.full_name) && (!templatesOnly || r.is_template)) : undefined;
  // A new search starts back at one window.
  const shown = more.q === q ? more.shown : RESULT_WINDOW;
  const repos = matches?.slice(0, shown);
  const hidden = (matches?.length ?? 0) - shown;
  // A token GitHub stopped refreshing mid-search asks for a reconnect instead of an error.
  const refusal = searching ? githubLinkRefusal(error) : undefined;

  return (
    <div className="space-y-4">
      <div className="relative">
        <SearchIcon
          className="absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground"
          aria-hidden
        />
        <Input
          value={text}
          onChange={(e) => setText(e.target.value)}
          placeholder="Search repositories…"
          aria-label={label}
          className="px-8"
        />
        {searching && isFetching && (
          <Spinner
            aria-label="Searching"
            className="absolute top-1/2 right-2.5 size-4 -translate-y-1/2 text-muted-foreground"
          />
        )}
      </div>
      {typed > 0 && !searching && (
        <p className="text-xs text-muted-foreground">
          Type at least {REPOSITORY_SEARCH_MIN_LENGTH} letters to search your repositories.
        </p>
      )}
      {!searching && openRow && (
        <ul className="divide-y divide-border border-y border-border">
          <li>{openRow.row}</li>
        </ul>
      )}
      {refusal && <ConnectGitHubPrompt state={refusal} />}
      {searching && error && !refusal && <ErrorDisplay error={error} title="Couldn't load repositories." />}
      {repos?.length === 0 && (
        <EmptyState
          title={templatesOnly ? "No template repositories match" : "No repositories match"}
          message={templatesOnly ? "A repository becomes one with Template repository in its settings on GitHub." : "Try a different search."}
          size="compact"
          action={onName && fullName.test(q) && <Button type="button" variant="outline" size="sm" onClick={() => onName(q)}>Use {q}</Button>}
        />
      )}
      {repos && repos.length > 0 && (
        <ul className="divide-y divide-border border-y border-border">
          {repos.map((repo) => (
            <RepositoryRow
              key={repo.id}
              repo={repo}
              busy={busyName === repo.full_name}
              onSelect={() => onSelect(repo)}
              open={openRow?.name === repo.full_name && openRow.row}
            />
          ))}
        </ul>
      )}
      {hidden > 0 && (
        <Button type="button" variant="ghost" size="sm" className="text-muted-foreground" onClick={() => setMore({ q, shown: shown + RESULT_WINDOW })}>
          Show {Math.min(hidden, RESULT_WINDOW)} more of <span className="font-mono tabular-nums">{hidden}</span>
        </Button>
      )}
      {searching && <RepositoryInstallHint host={host} />}
    </div>
  );
};
