import type { JSONContent } from "@tiptap/core";
import type { Node, Schema } from "@tiptap/pm/model";

// A part this editor has no way to show, as the code it is stored as. It begins as the server's own does (richtext/unread.go),
// which leaves it out of public pages and GitHub issues by that.
const asStored = (node: JSONContent): JSONContent => ({ type: "text", text: JSON.stringify({ unread: true, ...node }) });

const asCode = (node: JSONContent): JSONContent => ({ type: "codeBlock", attrs: { language: "json" }, content: [asStored(node)] });

const isUnread = (schema: Schema, node: JSONContent): boolean =>
  !schema.nodes[node.type ?? ""] ||
  (node.marks ?? []).some((mark) => !schema.marks[mark.type]) ||
  (node.content ?? []).some((child) => isUnread(schema, child));

const showNode = (schema: Schema, node: JSONContent, inline: boolean): JSONContent => {
  const type = schema.nodes[node.type ?? ""];
  if (!type) return inline ? { ...asStored(node), marks: [{ type: "code" }] } : asCode(node);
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

// Whether each part of the node may stand where it does. Not node.check(), which also refuses marks the editor reads and only
// sets in one way, such as bold on code.
const fits = (node: Node): boolean => {
  let valid = node.type.validContent(node.content);
  node.descendants((part) => {
    valid &&= part.type.validContent(part.content);
    return valid;
  });
  return valid;
};

// A live room deletes a block that holds what it may not, such as a paragraph in a paragraph, and says nothing.
export const showMisplaced = <T extends JSONContent>(schema: Schema, doc: T): T => ({
  ...doc,
  content: (doc.content ?? []).map((node) => {
    try {
      return fits(schema.nodeFromJSON(node)) ? node : asCode(node);
    } catch {
      return asCode(node);
    }
  }),
});
