import ts from "typescript";
import { expect, it } from "vitest";

// Read from disk like routePermissions.test.ts; vitest runs from web/.
const root = ts.sys.resolvePath(`${ts.sys.getCurrentDirectory()}/..`);
const sources = ["web/src", "native/src"]
  .flatMap((dir) => ts.sys.readDirectory(`${root}/${dir}`, [".ts", ".tsx"]))
  .filter((path) => !path.includes(".test."));

const cancels = new Set(["cancelQueries", "pauseReads"]);

const called = ({ expression }: ts.CallExpression) => (ts.isPropertyAccessExpression(expression) ? expression.name.text : expression.getText());

const find = <T extends ts.Node>(node: ts.Node, is: (n: ts.Node) => n is T): T[] => [
  ...(is(node) ? [node] : []),
  ...node.getChildren().flatMap((child) => find(child, is)),
];

const property = (options: ts.ObjectLiteralExpression, name: string) => options.properties.find((p) => p.name?.getText() === name);

it("every optimistic change that cancels a read asks again once it settles", () => {
  const files = sources.filter((path) => /cancelQueries|pauseReads/.test(ts.sys.readFile(path) ?? ""));
  const changes = files.flatMap((path) => {
    const source = ts.createSourceFile(path, ts.sys.readFile(path) ?? "", ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
    // A helper that cancels for a mutation counts as cancelling, wherever in the file onMutate calls it.
    const helpers = find(source, ts.isVariableDeclaration)
      .filter((d) => d.initializer && ts.isArrowFunction(d.initializer) && !d.name.getText().startsWith("use"))
      .filter((d) => find(d, ts.isCallExpression).some((call) => cancels.has(called(call))))
      .map((d) => d.name.getText());
    return find(source, ts.isObjectLiteralExpression).flatMap((options) => {
      const onMutate = property(options, "onMutate");
      const cancelling = !!onMutate && find(onMutate, ts.isCallExpression).some((call) => cancels.has(called(call)) || helpers.includes(called(call)));
      return cancelling ? [{ at: `${path.slice(root.length + 1)}:${source.getLineAndCharacterOfPosition(options.pos).line + 1}`, settles: !!property(options, "onSettled") }] : [];
    });
  });
  expect(changes.length).toBeGreaterThan(10);
  expect(changes.filter(({ settles }) => !settles).map(({ at }) => at)).toEqual([]);
});
