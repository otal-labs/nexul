import type { JSONContent } from "@tiptap/core";
import type { Schema } from "@tiptap/pm/model";

// A part this editor has no way to show, as the code it is stored as.
const asCode = (node: JSONContent): JSONContent => ({
  type: "codeBlock",
  attrs: { language: "json" },
  content: [{ type: "text", text: JSON.stringify(node, null, 2) }],
});

const isUnread = (schema: Schema, node: JSONContent): boolean =>
  !schema.nodes[node.type ?? ""] ||
  (node.marks ?? []).some((mark) => !schema.marks[mark.type]) ||
  (node.content ?? []).some((child) => isUnread(schema, child));

const showNode = (schema: Schema, node: JSONContent, inline: boolean): JSONContent => {
  const type = schema.nodes[node.type ?? ""];
  if (!type) return inline ? { type: "text", text: JSON.stringify(node), marks: [{ type: "code" }] } : asCode(node);
  return {
    ...node,
    ...(node.marks ? { marks: node.marks.filter((mark) => schema.marks[mark.type]) } : {}),
    ...(node.content ? { content: node.content.map((child) => showNode(schema, child, type.inlineContent)) } : {}),
  };
};

// One node of a type the editor doesn't know, from another version or sent over the API, made it open the whole text blank, and
// the next save took its place. Such a part is shown as code instead, and a mark it doesn't know is left out.
export const showUnread = <T extends JSONContent>(schema: Schema, doc: T): T =>
  (doc.content ?? []).some((node) => isUnread(schema, node))
    ? { ...doc, content: (doc.content ?? []).map((node) => showNode(schema, node, false)) }
    : doc;

// A live room deletes a block that holds what it may not, such as a paragraph in a paragraph, and says nothing.
export const showMisplaced = <T extends JSONContent>(schema: Schema, doc: T): T => ({
  ...doc,
  content: (doc.content ?? []).map((node) => {
    try {
      schema.nodeFromJSON(node).check();
      return node;
    } catch {
      return asCode(node);
    }
  }),
});
