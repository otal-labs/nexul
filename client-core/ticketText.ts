import { isAttachmentPath, mapOutsideCode } from "@nexul/client-core/chat";

// A ticket's text can be a stranger's (mail, a form, a board, an import), so a page in it runs only on the reader's
// tap or click, named as the ticket's.
export const TICKET_PAGE_AUTHOR = "this ticket";

// Whether a member filed the ticket, themselves or through their agent; anything else, or no reporter, brought its
// text from outside.
export const reportedByMember = (reporter: { kind: string } | undefined): boolean =>
  reporter?.kind === "user" || reporter?.kind === "user:mcp";

// An image the reader must ask for in text no member wrote: any but the instance's own attachments, so opening the
// text tells no other server who read it.
export const holdsImage = (src: string): boolean => src.trim() !== "" && !isAttachmentPath(src.trim());

// The site a held image would come from, as its button names it.
export const imageHost = (src: string): string => {
  try {
    return new URL(src).host || "another site";
  } catch {
    return "another site";
  }
};

// An inline image, ![alt](destination), its destination being everything up to the closing parenthesis.
// An escaped "!" is text, and its link stays a link.
const inlineImage = /(?<=(?<!\\)(?:\\\\)*)!\[((?:\\.|[^\]\\])*)\]\(([^)]*)\)/g;

// Any image syntax left, a reference one or one this reading did not split, unless it is an attachment's.
const otherImage = /(?<=(?<!\\)(?:\\\\)*)!(?=\[)(?!\[(?:\\.|[^\]\\])*\]\(\s*<?\/api\/attachments\/)/g;

// Markdown with every held image turned into a link the reader follows to see it, so a renderer loads none of them;
// an attachment stays an image, and a code block, which shows no image, keeps its text. What it cannot read as an
// inline image loses its "!", so it fails closed.
export const holdOutsideImages = (markdown: string): string => {
  const held = mapOutsideCode(markdown, holdText);
  // Holding can move a fence (a dropped alt text opens a ~~~ block that swallows a kept one), so then hold everything.
  return mapOutsideCode(held, holdText) === held ? held : holdText(markdown);
};

const holdText = (markdown: string): string =>
  markdown
    .replace(inlineImage, (whole, _alt: string, inner: string) => {
      const src = (inner.trim().split(/\s+/)[0] ?? "").replace(/^<|>$/g, "");
      if (!holdsImage(src)) return whole;
      return `[Show image from ${imageHost(src)}](${inner})`;
    })
    .replace(otherImage, "\\!");
