import { parseRichBody, type RichNode } from "@/models/Doc";

// A task line as the markdown renderer reads one, quotes included, so counts and ticks match the boxes it draws.
const TASK_LINE = /^((?:[ \t]*>)*[ \t]*[-*+][ \t]+\[)([ xX])(\](?=[ \t]|$))(.*)$/;
const FENCE = /^ {0,3}(`{3,}|~{3,})/;

interface TaskLine {
  line: number;
  text: string;
}

// The task lines of a markdown text in order, skipping fenced blocks, which the renderer draws as code.
const markdownTasks = (markdown: string): TaskLine[] => {
  const tasks: TaskLine[] = [];
  let open = "";
  markdown.split("\n").forEach((line, i) => {
    const fence = FENCE.exec(line);
    if (open) {
      if (fence?.[1] && fence[1][0] === open[0] && fence[1].length >= open.length && line.slice(fence[0].length).trim() === "") open = "";
      return;
    }
    if (fence?.[1]) {
      open = fence[1];
      return;
    }
    const task = TASK_LINE.exec(line);
    if (task) tasks.push({ line: i, text: task[4] ?? "" });
  });
  return tasks;
};

// Where each text's boxes start in the whole body's count: the boxes of the texts before it.
export const taskStarts = (texts: string[]): number[] =>
  texts.reduce<number[]>((starts, text, i) => [...starts, (starts[i] ?? 0) + markdownTasks(text).length], [0]);

// The renderer reports a line's plain text, so both sides drop link targets, marks and spacing before they compare.
const plain = (text: string) =>
  text
    .replace(/\]\([^)]*\)/g, "")
    .replace(/[^\p{L}\p{N}]+/gu, "")
    .toLowerCase();

const nodeText = (node: RichNode): string => {
  if (node.type === "text") return node.text ?? "";
  if (node.type === "mention") return String(node.attrs?.label ?? "");
  return (node.content ?? []).map(nodeText).join("");
};

interface Walk {
  seen: number;
  // Set once the target item is reached: whether its text matched and it was flipped.
  flipped?: boolean;
}

// Depth first, a parent item before its nested ones, the order richBodyToMarkdown writes them in.
const flipTaskItem = (nodes: RichNode[], target: number, text: string, walk: Walk): RichNode[] =>
  nodes.map((node) => {
    if (walk.flipped !== undefined) return node;
    if (node.type === "taskItem" && walk.seen++ === target) {
      walk.flipped = plain(nodeText(node.content?.[0] ?? { type: "text" })) === plain(text);
      return walk.flipped ? { ...node, attrs: { ...node.attrs, checked: node.attrs?.checked !== true } } : node;
    }
    return node.content ? { ...node, content: flipTaskItem(node.content, target, text, walk) } : node;
  });

// The body with its index-th box flipped, kept in the format it was written in (the server counts a markdown body's
// Definition of done); null when that box's text isn't the one tapped, so a body that moved underneath is never ticked.
export const toggleTask = (body: string, index: number, text: string): string | null => {
  const blocks = parseRichBody(body);
  if (!blocks) {
    const task = markdownTasks(body)[index];
    if (!task || plain(task.text) !== plain(text)) return null;
    const lines = body.split("\n");
    lines[task.line] = (lines[task.line] ?? "").replace(TASK_LINE, (_, open: string, mark: string, close: string, rest: string) => `${open}${mark === " " ? "x" : " "}${close}${rest}`);
    return lines.join("\n");
  }
  const walk: Walk = { seen: 0 };
  const nodes = flipTaskItem(blocks, index, text, walk);
  if (!walk.flipped) return null;
  return JSON.stringify(Array.isArray(JSON.parse(body)) ? nodes : { type: "doc", content: nodes });
};

const DONE_SECTION = /^#{1,6}[ \t]+definition of done[ \t]*$/im;

// Whether a body has a Definition of done heading, so a ticket without one reads no evidence for it.
export const hasDoneSection = (markdown: string): boolean => DONE_SECTION.test(markdown);
