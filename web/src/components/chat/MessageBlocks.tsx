import { MessageCode } from "@/components/chat/MessageCode";
import { MessageInlines } from "@/components/chat/MessageInlines";
import { cn } from "@/lib/utils";
import type { MessageToken } from "@/utils/RichtextUtility";

type TokenOf<T extends MessageToken["type"]> = Extract<MessageToken, { type: T }>;

interface BlockProps<T> {
  token: T;
  mentionHandles: string[];
}

// Each line finds its own direction; a dir on it would hide its text from the dir="auto" of the list or quote around it.
const BIDI = "[unicode-bidi:plaintext]";

// Steps above the stream's 14px, and under the page's own headings in rank.
const HEADINGS = { 1: ["h3", "text-lg"], 2: ["h4", "text-base"], 3: ["h5", ""] } as const;

const Heading = ({ token, mentionHandles }: BlockProps<TokenOf<"heading">>) => {
  const [Tag, size] = HEADINGS[token.depth as keyof typeof HEADINGS] ?? (["h6", ""] as const);
  return (
    <Tag className={cn("pt-1 font-semibold text-foreground first:pt-0", BIDI, size)}>
      <MessageInlines tokens={token.tokens as MessageToken[]} mentionHandles={mentionHandles} />
    </Tag>
  );
};

const List = ({ token, mentionHandles }: BlockProps<TokenOf<"list">>) => {
  const Tag = token.ordered ? "ol" : "ul";
  return (
    <Tag
      dir="auto"
      start={token.ordered && token.start !== "" ? token.start : undefined}
      className={cn("space-y-0.5 ps-5 marker:text-muted-foreground marker:tabular-nums", token.ordered ? "list-decimal" : "list-disc")}
    >
      {token.items.map((item, i) => (
        <li key={i} className={cn("space-y-0.5", BIDI, item.task && "-ms-5 list-none")}>
          <MessageBlocks tokens={item.tokens as MessageToken[]} mentionHandles={mentionHandles} />
        </li>
      ))}
    </Tag>
  );
};

// A wide table scrolls in its own box, so its words break only where a word ends.
const Table = ({ token, mentionHandles }: BlockProps<TokenOf<"table">>) => (
  <div className="overflow-x-auto">
    <table dir="auto" className="border-collapse tabular-nums">
      <thead>
        <tr>
          {token.header.map((cell, i) => (
            <th key={i} className="border-b border-input py-1 pe-4 text-start align-top font-medium">
              <MessageInlines tokens={cell.tokens as MessageToken[]} mentionHandles={mentionHandles} />
            </th>
          ))}
        </tr>
      </thead>
      <tbody>
        {token.rows.map((row, i) => (
          <tr key={i}>
            {row.map((cell, j) => (
              <td key={j} className="border-b border-border py-1 pe-4 align-top">
                <MessageInlines tokens={cell.tokens as MessageToken[]} mentionHandles={mentionHandles} />
              </td>
            ))}
          </tr>
        ))}
      </tbody>
    </table>
  </div>
);

const Block = ({ token, mentionHandles }: BlockProps<MessageToken>) => (
  <>
    {token.type === "heading" && <Heading token={token} mentionHandles={mentionHandles} />}
    {token.type === "paragraph" && (
      <p className={BIDI}>
        <MessageInlines tokens={token.tokens as MessageToken[]} mentionHandles={mentionHandles} />
      </p>
    )}
    {(token.type === "text" || token.type === "checkbox") && (
      <MessageInlines tokens={("tokens" in token && (token.tokens as MessageToken[])) || [token]} mentionHandles={mentionHandles} />
    )}
    {token.type === "list" && <List token={token} mentionHandles={mentionHandles} />}
    {token.type === "blockquote" && (
      <blockquote dir="auto" className="space-y-2 border-s-2 border-input ps-2.5">
        <MessageBlocks tokens={token.tokens as MessageToken[]} mentionHandles={mentionHandles} />
      </blockquote>
    )}
    {token.type === "code" && <MessageCode code={token.text} />}
    {token.type === "table" && <Table token={token} mentionHandles={mentionHandles} />}
    {token.type === "hr" && <hr className="border-border" />}
  </>
);

interface MessageBlocksProps {
  tokens: MessageToken[];
  mentionHandles: string[];
}

export const MessageBlocks = ({ tokens, mentionHandles }: MessageBlocksProps) =>
  tokens.map((token, i) => <Block key={i} token={token} mentionHandles={mentionHandles} />);
