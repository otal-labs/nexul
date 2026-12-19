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
