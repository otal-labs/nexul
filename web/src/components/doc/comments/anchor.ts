interface PmNode {
  text?: string;
  content?: PmNode[];
}

// A block's text runs together, as a reader selects it; blocks are spaced apart.
const pmText = (node: PmNode): string => node.text ?? (node.content ?? []).map(pmText).join("") + " ";

// The stored body is editor JSON, or markdown on docs no editor has saved yet.
const plainText = (body: string): string => {
  if (!body.startsWith("{")) return body;
  try {
    return pmText(JSON.parse(body) as PmNode);
  } catch {
    return body;
  }
};

// Markdown marks and spacing differ between the body and the text a reader selected, so both are compared bare.
const bare = (s: string) => s.replace(/[*_`~#>[\]()|\\]/g, "").replace(/\s+/g, " ").trim().toLowerCase();

// Whether the commented text is still in the doc; the anchor follows edits for as long as its words survive them.
export const anchorFound = (body: string, anchor: string) => bare(plainText(body)).includes(bare(anchor));
