import type { CSSProperties } from "react";

import { DiscordTimeChip } from "@/components/chat/DiscordTimeChip";
import { MessageLink } from "@/components/chat/MessageLink";
import { cn } from "@/lib/utils";
import { parseDiscordMarkdown, type InlinePart, type MarkdownLine } from "@nexul/client-core/discordMarkdown";

const InlineParts = ({ parts }: { parts: InlinePart[] }) => parts.map((part, i) => <Inline key={i} part={part} />);

const Inline = ({ part }: { part: InlinePart }) => (
  <>
    {part.kind === "text" && part.text}
    {part.kind === "mention" && <strong className="font-semibold">{part.text}</strong>}
    {part.kind === "code" && <code dir="ltr" className="rounded-sm bg-surface-2 px-1 py-px font-mono text-[0.85em]">{part.text}</code>}
    {part.kind === "bold" && (
      <strong className="font-semibold">
        <InlineParts parts={part.parts} />
      </strong>
    )}
    {part.kind === "italic" && (
      <em>
        <InlineParts parts={part.parts} />
      </em>
    )}
    {part.kind === "link" && (
      <a href={part.url} title={part.url} target="_blank" rel="noopener noreferrer" className="underline underline-offset-2">
        <InlineParts parts={part.parts} />
      </a>
    )}
    {part.kind === "url" && <MessageLink url={part.url} />}
    {part.kind === "time" && <DiscordTimeChip time={part.time} />}
  </>
);

const NUMBERED = /^(\d+\.)(\s.*)$/s;

// A numbered line's marker takes tabular figures, so "1." is as wide as "2." and the lines' text starts level.
// Set with maxLines: each line also stops after that many rendered lines, so one long line can't run the full height.
const CLAMP = "line-clamp-(--clamp-lines)";

const TextLine = ({ parts, clamped }: { parts: InlinePart[]; clamped: boolean }) => {
  const [first, ...rest] = parts;
  const numbered = first?.kind === "text" ? NUMBERED.exec(first.text) : null;
  return (
    <p dir="auto" className={cn(clamped && CLAMP)}>
      {!numbered && <InlineParts parts={parts} />}
      {numbered && (
        <>
          <span className="tabular-nums">{numbered[1]}</span>
          {numbered[2]}
          <InlineParts parts={rest} />
        </>
      )}
    </p>
  );
};

const Line = ({ line, clamped }: { line: MarkdownLine; clamped: boolean }) => (
  <>
    {line.kind === "blank" && <p aria-hidden className="h-2" />}
    {line.kind === "text" && <TextLine parts={line.parts} clamped={clamped} />}
    {line.kind === "item" && (
      <p dir="auto" className="flex gap-1.5 ps-1">
        <span aria-hidden>•</span>
        <span className={cn("min-w-0", clamped && CLAMP)}>
          <InlineParts parts={line.parts} />
        </span>
      </p>
    )}
    {line.kind === "quote" && (
      <p dir="auto" className={cn("border-s-2 border-border ps-2", clamped && CLAMP)}>
        <InlineParts parts={line.parts} />
      </p>
    )}
  </>
);

interface DiscordMarkdownProps {
  text: string;
  mentionHandles?: string[];
  className?: string | undefined;
  // maxLines keeps the first source lines whole, where a clamp would cut the last one or end it in an ellipsis.
  maxLines?: number | undefined;
}

// Bot content and a meeting's notes; people's and the Agent's messages keep their own renderers.
export const DiscordMarkdown = ({ text, mentionHandles, className, maxLines }: DiscordMarkdownProps) => (
  <div className={cn("wrap-anywhere", className)} style={maxLines ? ({ "--clamp-lines": maxLines } as CSSProperties) : undefined}>
    {parseDiscordMarkdown(text, mentionHandles).slice(0, maxLines).map((line, i) => (
      <Line key={i} line={line} clamped={!!maxLines} />
    ))}
  </div>
);

// A one-line value inside a sentence of facts, so its link or code stays inline.
export const DiscordInline = ({ text, className }: { text: string; className?: string | undefined }) => (
  <span className={cn("wrap-anywhere", className)}>
    {parseDiscordMarkdown(text).map((line, i) => line.kind !== "blank" && <InlineParts key={i} parts={line.parts} />)}
  </span>
);
