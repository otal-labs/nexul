import { hasDoneSection, taskStarts, toggleTask } from "@/models/TaskList";

const markdown = [
  "Steps first.",
  "",
  "```",
  "- [ ] not a box, it's code",
  "```",
  "",
  "## Definition of done",
  "",
  "- [ ] Tests added",
  "  - [x] Guide page **updated**",
  "> - [ ] Quoted line",
].join("\n");

const task = (text: string, checked: boolean, content: object[] = []) => ({
  type: "taskItem",
  attrs: { checked },
  content: [{ type: "paragraph", content: [{ type: "text", text }] }, ...content],
});
const doc = {
  type: "doc",
  content: [
    { type: "taskList", content: [task("Parent", false, [{ type: "taskList", content: [task("Child", false)] }])] },
    { type: "taskList", content: [task("Last", true)] },
  ],
};

describe("ticking a box in a body", () => {
  test("a markdown body flips the tapped line only, skipping fenced lines, and stays markdown", () => {
    expect(toggleTask(markdown, 1, "Guide page updated")).toBe(markdown.replace("  - [x] Guide", "  - [ ] Guide"));
    expect(toggleTask(markdown, 0, "Tests added")).toBe(markdown.replace("- [ ] Tests added", "- [x] Tests added"));
    expect(toggleTask(markdown, 2, "Quoted line")).toBe(markdown.replace("> - [ ] Quoted", "> - [x] Quoted"));
  });

  test("numbered boxes count and code never changes, so the tapped box is the one ticked", () => {
    const steps = "## Steps\n\n1. [ ] Reproduce\n2. [ ] Fix\n\n## Definition of done\n\n- [ ] Tests added";
    expect(toggleTask(steps, 2, "Tests added")).toBe(steps.replace("- [ ] Tests", "- [x] Tests"));
    const twice = "1. [ ] Tests added\n\n## Definition of done\n\n- [ ] Tests added";
    expect(toggleTask(twice, 0, "Tests added")).toBe(twice.replace("1. [ ]", "1. [x]"));
    const example = "Example:\n\n    - [ ] Tests added\n\n## Definition of done\n\n- [ ] Tests added";
    expect(toggleTask(example, 0, "Tests added")).toBe("Example:\n\n    - [ ] Tests added\n\n## Definition of done\n\n- [x] Tests added");
    expect(taskStarts(["- [ ] Parent\n\n    - [ ] Child"])).toEqual([0, 2]);
  });

  test("a CRLF body ticks and keeps its line endings", () => {
    const crlf = "## Definition of done\r\n\r\n- [ ] Tests added\r\n- [ ] Guide page updated\r\n";
    expect(toggleTask(crlf, 1, "Guide page updated")).toBe(crlf.replace("- [ ] Guide", "- [x] Guide"));
  });

  test("a box in a table isn't drawn, so it isn't counted", () => {
    const cell = { type: "table", content: [{ type: "tableRow", content: [{ type: "tableCell", content: [{ type: "taskList", content: [task("Tests added", false)] }] }] }] };
    const body = JSON.stringify({ type: "doc", content: [cell, { type: "taskList", content: [task("Tests added", false)] }] });
    const ticked = JSON.parse(toggleTask(body, 0, "Tests added") ?? "null");
    expect(ticked.content[0]).toEqual(cell);
    expect(ticked.content[1].content[0].attrs.checked).toBe(true);
  });

  test("a mention matches the name the screen draws for it", () => {
    const line = { type: "paragraph", content: [{ type: "text", text: "Ask " }, { type: "mention", attrs: { type: "person", id: "u1", label: "alice" } }] };
    const body = JSON.stringify({ type: "doc", content: [{ type: "taskList", content: [{ type: "taskItem", attrs: { checked: false }, content: [line] }] }] });
    expect(JSON.parse(toggleTask(body, 0, "Ask @Alice Smith") ?? "null").content[0].content[0].attrs.checked).toBe(true);
    expect(toggleTask(body, 0, "Tell alice")).toBeNull();
  });

  test("a rich body counts a parent item before its nested ones", () => {
    const ticked = JSON.parse(toggleTask(JSON.stringify(doc), 1, "Child") ?? "null");
    expect(ticked.content[0].content[0].attrs.checked).toBe(false);
    expect(ticked.content[0].content[0].content[1].content[0].attrs.checked).toBe(true);
    expect(JSON.parse(toggleTask(JSON.stringify(doc), 2, "Last") ?? "null").content[1].content[0].attrs.checked).toBe(false);
  });

  test("a box whose text isn't the one tapped is left alone, so a body that moved underneath is never ticked", () => {
    expect(toggleTask(markdown, 0, "Guide page updated")).toBeNull();
    expect(toggleTask(JSON.stringify(doc), 0, "Child")).toBeNull();
    expect(toggleTask(markdown, 7, "Tests added")).toBeNull();
  });

  test("each text's boxes start after the boxes of the texts before it", () => {
    expect(taskStarts([markdown, "no boxes", "- [ ] one"])).toEqual([0, 3, 3, 4]);
  });

  test("only a body with a Definition of done heading reads its count", () => {
    expect(hasDoneSection(markdown)).toBe(true);
    expect(hasDoneSection("- [ ] Tests added")).toBe(false);
  });
});
