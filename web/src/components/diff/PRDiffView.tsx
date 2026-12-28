import { useCallback, useMemo } from "react";

import { repoHostName } from "@nexul/client-core/gitHosts";
import { lineKey, patchRows, rowLine } from "@nexul/client-core/patch";

import { DiffFileCard } from "@/components/diff/DiffFileCard";
import { ApartLineDraft } from "@/components/diff/ApartLineDraft";
import { LineComment } from "@/components/diff/LineComment";
import { LinePlace } from "@/components/diff/LinePlace";
import { InlineNotice } from "@/components/InlineNotice";
import { useFetchLineComments, usePostLineComment } from "@/hooks/DiffHooks";
import { useRepoLinks } from "@/hooks/GitHostHooks";
import { useActionState } from "@/hooks/useActionState";
import { lineOfKey, useLineDraftKeys, type LineAt } from "@/hooks/LineDraftHooks";
import type { Message } from "@/models/Chat";
import type { DiffFile, PRDiff } from "@/models/Diff";
import type { PRLink, Ticket } from "@/models/Ticket";

interface PRDiffViewProps {
  ticket: Ticket;
  workspaceId: string;
  pr: PRLink;
  diff: PRDiff;
}

// Files open on their own until this many lines are drawn, so a huge pull request opens fast; the rest open on a click.
const OPEN_LINES = 1000;

const opensAtFirst = (files: DiffFile[]): Set<string> => {
  let drawn = 0;
  const open = new Set<string>();
  for (const file of files) {
    const lines = file.patch.split("\n").length;
    if (drawn + lines > OPEN_LINES) continue;
    drawn += lines;
    open.add(file.path);
  }
  return open;
};

const NO_COMMENTS: Message[] = [];
const NO_LINES: string[] = [];

// A comment goes under its line when the diff shows that line at the commit it was made on; any other is listed apart.
// One not posted yet goes on its line at any commit, and apart only when the diff has no such line.
const place = (comments: Message[], draftKeys: string[], pr: PRLink, diff: PRDiff) => {
  const repo = `${pr.owner}/${pr.repo}`.toLowerCase();
  const placed = new Map<string, Message[]>();
  const apart: Message[] = [];
  const drafted = new Map<string, string[]>();
  const draftsApart: string[] = [];
  const shown = new Map<string, Set<string>>();
  const lines = (path: string) => {
    const known = shown.get(path);
    if (known) return known;
    const rows = patchRows(diff.files.find((f) => f.path === path)?.patch ?? "").map(rowLine);
    const keys = new Set(rows.flatMap((at) => (at ? [lineKey(at.side, at.line)] : [])));
    shown.set(path, keys);
    return keys;
  };
  for (const comment of comments) {
    const at = comment.diff_line;
    if (!at || at.number !== pr.number || at.repo.toLowerCase() !== repo) continue;
    if (!diff.head_sha.startsWith(at.commit) || !lines(at.path).has(lineKey(at.side, at.line))) {
      apart.push(comment);
      continue;
    }
    placed.set(at.path, [...(placed.get(at.path) ?? []), comment]);
  }
  for (const draftKey of draftKeys) {
    const at = lineOfKey(pr, draftKey);
    const key = lineKey(at.side, at.line);
    if (!lines(at.path).has(key)) {
      draftsApart.push(draftKey);
      continue;
    }
    drafted.set(at.path, [...(drafted.get(at.path) ?? []), key]);
  }
  return { placed, apart, drafted, draftsApart };
};

export const PRDiffView = ({ ticket, workspaceId, pr, diff }: PRDiffViewProps) => {
  const { data } = useFetchLineComments(ticket.id);
  const links = useRepoLinks(pr);
  const { mutateAsync } = usePostLineComment(workspaceId, ticket.id);
  const canComment = useActionState({ permission: "channels:post", projectId: ticket.project_id }).state === "live";
  const open = useMemo(() => opensAtFirst(diff.files), [diff.files]);
  const draftKeys = useLineDraftKeys(pr);
  const { placed, apart, drafted, draftsApart } = useMemo(() => place(data?.comments ?? NO_COMMENTS, draftKeys, pr, diff), [data, draftKeys, pr, diff]);

  const comment = useCallback(
    (body: string, at: LineAt) =>
      mutateAsync({ body, line: { repo: `${pr.owner}/${pr.repo}`, number: pr.number, commit: diff.head_sha, ...at } }),
    [mutateAsync, pr.owner, pr.repo, pr.number, diff.head_sha],
  );

  return (
    <div className="space-y-3">
      <p className="text-xs text-muted-foreground tabular-nums">
        {diff.files.length === 1 ? "1 file" : `${diff.files.length} files`} at <span className="font-mono">{diff.head_sha.slice(0, 7)}</span>
      </p>
      {diff.cut && (
        <InlineNotice tone="info" title="Part of this diff is not shown">
          It stops at 300 files, 200 KB a file and 1 MB in all, and leaves out a file whose name can't be read.{" "}
          <a className="underline" href={links.pullFiles(pr.number)} target="_blank" rel="noreferrer">
            Read all of it on {repoHostName(pr.owner)}
          </a>
        </InlineNotice>
      )}
      {apart.length + draftsApart.length > 0 && (
        <section className="space-y-2 rounded-lg border p-3">
          <h3 className="text-sm font-medium">Comments not on this diff</h3>
          <ul className="space-y-3">
            {apart.map((message) => (
              <ApartComment key={message.id} message={message} head={diff.head_sha} />
            ))}
            {draftsApart.map((key) => (
              <ApartLineDraft key={key} draftKey={key} head={diff.head_sha} />
            ))}
          </ul>
        </section>
      )}
      {diff.files.map((file) => (
        <DiffFileCard
          key={file.path}
          pr={pr}
          file={file}
          comments={placed.get(file.path) ?? NO_COMMENTS}
          startsOpen={open.has(file.path)}
          head={diff.head_sha}
          drafted={drafted.get(file.path) ?? NO_LINES}
          canComment={canComment}
          onComment={comment}
        />
      ))}
    </div>
  );
};

const ApartComment = ({ message, head }: { message: Message; head: string }) => {
  const at = message.diff_line;
  if (!at) return null;
  return (
    <li className="space-y-1">
      <p className="text-xs text-muted-foreground">
        <LinePlace at={at} head={head} />
      </p>
      <ul>
        <LineComment message={message} />
      </ul>
    </li>
  );
};
