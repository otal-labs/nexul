interface RichNode {
  type?: string;
  text?: string;
  attrs?: { label?: unknown };
  content?: RichNode[];
}

const GAP = " · ";

const textBlocks = new Set(["paragraph", "heading", "codeBlock"]);

// A text block's runs join as written; a container's blocks and a hard break leave a gap, so list items stay apart.
const plainText = (node: RichNode): string => {
  if (node.text) return node.text;
  if (node.type === "hardBreak") return GAP;
  if (node.type === "mention") return typeof node.attrs?.label === "string" ? node.attrs.label : "";
  return (node.content ?? [])
    .map(plainText)
    .filter((text) => text !== "")
    .join(textBlocks.has(node.type ?? "") ? "" : GAP);
};

const firstLine = (body: string): string =>
  (body.split("\n").find((line) => line.trim() !== "") ?? "").trim().replace(/^[#>*\- ]+/, "");

// The body's blocks, or undefined for a legacy markdown body.
const blocksOf = (body: string): RichNode[] | undefined => {
  try {
    const root = JSON.parse(body) as RichNode | RichNode[] | null;
    if (Array.isArray(root)) return root;
    return root?.type === "doc" ? (root.content ?? []) : undefined;
  } catch {
    return undefined;
  }
};

// The client's copy of the server's richtext.Snippet, uncut: the first prose block's text, else the first heading's,
// else a legacy body's first line. client-core/testdata/mirrored.json holds both to the same answers.
export const bodySnippet = (body: string): string => {
  const blocks = blocksOf(body);
  if (!blocks) return firstLine(body);
  const texts = blocks.map((block) => ({ heading: block.type === "heading", text: plainText(block).trim() }));
  const prose = texts.find((t) => !t.heading && t.text !== "");
  return (prose ?? texts.find((t) => t.text !== ""))?.text ?? "";
};
