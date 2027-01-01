import { SquareCheckIcon, SquareIcon } from "lucide-react";
import type { ReactNode } from "react";
import { Link } from "react-router";

import { isAttachmentPath } from "@nexul/client-core/chat";
import { httpUrl } from "@nexul/client-core/embed";
import { imageHost } from "@nexul/client-core/ticketText";

import { MessageFile } from "@/components/chat/MessageFile";
import { MessageImage } from "@/components/chat/MessageImage";
import { MessageLink } from "@/components/chat/MessageLink";
import { MessageText } from "@/components/chat/MessageText";
import { parseInstanceLink } from "@/utils/MessageTextUtility";
import type { MessageToken } from "@/utils/RichtextUtility";

type TokenOf<T extends MessageToken["type"]> = Extract<MessageToken, { type: T }>;

// Only http(s) and this instance's own pages lead anywhere, so a javascript: or data: target stays text.
const linkTarget = (href: string): string | undefined => (href.startsWith("/") ? `${window.location.origin}${href}` : httpUrl(href));

// The words are the sender's and may name another address, so the title says where it really goes.
const LabelledLink = ({ url, children }: { url: string; children: ReactNode }) => {
  const inApp = parseInstanceLink(url, window.location.origin);
  return (
    <>
      {inApp && (
        <Link to={inApp.path} title={url} className="underline underline-offset-2">
          {children}
        </Link>
      )}
      {!inApp && (
        <a href={url} title={url} target="_blank" rel="noopener noreferrer" className="underline underline-offset-2">
          {children}
        </a>
      )}
    </>
  );
};

interface InlineProps<T> {
  token: T;
  mentionHandles: string[];
}

const LinkToken = ({ token, mentionHandles }: InlineProps<TokenOf<"link">>) => {
  const { href, raw } = token;
  const file = isAttachmentPath(href);
  const url = file ? undefined : linkTarget(href);
  const bare = raw === href || raw === `<${href}>`;
  return (
    <>
      {file && <MessageFile src={href} name={token.text} />}
      {!file && !url && <MessageText text={raw} mentionHandles={mentionHandles} />}
      {url && bare && <MessageLink url={url} />}
      {url && !bare && (
        <LabelledLink url={url}>
          <MessageInlines tokens={token.tokens as MessageToken[]} mentionHandles={mentionHandles} inLink />
        </LabelledLink>
      )}
    </>
  );
};

// An image from another site is a link, so reading a message tells no other server who read it.
const ImageToken = ({ token, mentionHandles }: InlineProps<TokenOf<"image">>) => {
  const attached = isAttachmentPath(token.href);
  const url = attached ? undefined : httpUrl(token.href);
  return (
    <>
      {attached && <MessageImage src={token.href} alt={token.text} />}
      {url && <LabelledLink url={url}>{`Show image from ${imageHost(url)}`}</LabelledLink>}
      {!attached && !url && <MessageText text={token.raw} mentionHandles={mentionHandles} />}
    </>
  );
};

const TaskMark = ({ checked }: { checked: boolean }) => {
  const Icon = checked ? SquareCheckIcon : SquareIcon;
  return <Icon role="img" aria-label={checked ? "Done" : "To do"} className="me-1 inline size-4 align-[-0.2em] text-muted-foreground" />;
};

interface MessageInlinesProps {
  tokens: MessageToken[];
  mentionHandles: string[];
  // A link's words hold no second link, mention or time chip: two targets under one press are ambiguous.
  inLink?: boolean;
}

const InlineToken = ({ token, mentionHandles, inLink }: InlineProps<MessageToken> & { inLink: boolean }) => {
  const nested = "tokens" in token && token.tokens && (
    <MessageInlines tokens={token.tokens as MessageToken[]} mentionHandles={mentionHandles} inLink={inLink} />
  );
  return (
    <>
      {(token.type === "text" || token.type === "escape") && inLink && token.text}
      {(token.type === "text" || token.type === "escape") && !inLink && <MessageText text={token.text} mentionHandles={mentionHandles} />}
      {token.type === "br" && "\n"}
      {token.type === "strong" && <strong className="font-semibold">{nested}</strong>}
      {token.type === "em" && <em>{nested}</em>}
      {token.type === "del" && <del>{nested}</del>}
      {token.type === "codespan" && (
        <code dir="ltr" className="rounded-sm bg-surface-2 px-1 py-px font-mono text-[0.85em]">
          {token.text}
        </code>
      )}
      {token.type === "link" && <LinkToken token={token} mentionHandles={mentionHandles} />}
      {token.type === "image" && !inLink && <ImageToken token={token} mentionHandles={mentionHandles} />}
      {token.type === "image" && inLink && (token.text || "Image")}
      {token.type === "checkbox" && <TaskMark checked={token.checked} />}
    </>
  );
};

export const MessageInlines = ({ tokens, mentionHandles, inLink = false }: MessageInlinesProps) =>
  tokens.map((token, i) => <InlineToken key={i} token={token} mentionHandles={mentionHandles} inLink={inLink} />);
