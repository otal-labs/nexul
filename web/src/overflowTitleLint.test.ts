// @vitest-environment node
import { ESLint } from "eslint";
import { beforeAll, describe, expect, it } from "vitest";

// Vitest runs from web/, so ESLint finds eslint.config.js there and lints the probe as a file under src/.
const lint = async (code: string) => {
  const [result] = await new ESLint().lintText(code, { filePath: "src/components/Probe.tsx" });
  return result!.messages.filter((m) => m.message.includes("OverflowCount")).map((m) => m.line);
};

// ESLint's first run loads its config and plugins, which under a loaded run pushed the first case past 5s; paying it here keeps each case's budget for its own lint.
beforeAll(async () => {
  await lint("");
}, 60_000);

describe("the title-list lint rule", () => {
  it("fails a DOM element whose title joins a list, and passes a component's title prop", async () => {
    const code = [
      'export const Hidden = ({ names }: { names: string[] }) => <span title={names.join(", ")}>+{names.length}</span>;',
      'export const Mapped = ({ names }: { names: string[] }) => <p title={names.map((n) => n.trim()).join(", ")}>x</p>;',
      'const Notice = ({ title }: { title: string }) => <h3>{title}</h3>;',
      'export const Heading = ({ names }: { names: string[] }) => <Notice title={`${names.join(", ")} changed`} />;',
      'export const Single = ({ name }: { name: string }) => <span title={name}>{name}</span>;',
    ].join("\n");

    expect(await lint(code)).toEqual([1, 2]);
  });

  it("fails a tooltip that holds a joined list, and passes one that holds a single fact", async () => {
    const code = [
      'import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";',
      'export const Joined = ({ names }: { names: string[] }) => <Tooltip><TooltipTrigger>+{names.length}</TooltipTrigger><TooltipContent>{names.join(", ")}</TooltipContent></Tooltip>;',
      'export const Sentence = ({ names }: { names: string[] }) => <Tooltip><TooltipTrigger>x</TooltipTrigger><TooltipContent>{`Everyone but ${names.join(", ")}`}</TooltipContent></Tooltip>;',
      'export const Single = ({ name }: { name: string }) => <Tooltip><TooltipTrigger>x</TooltipTrigger><TooltipContent>{name}</TooltipContent></Tooltip>;',
    ].join("\n");

    expect(await lint(code)).toEqual([2, 3]);
  });

  it("fails a tooltip that holds a list joined into a variable first", async () => {
    const code = [
      'import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";',
      'export const Seen = ({ names }: { names: string[] }) => {',
      '  const text = `Everyone but ${names.join(", ")}`;',
      '  return <Tooltip><TooltipTrigger>x</TooltipTrigger><TooltipContent>{text}</TooltipContent></Tooltip>;',
      '};',
    ].join("\n");

    expect(await lint(code)).toEqual([4]);
  });

  it("fails a hand-written count of hidden items, and passes one drawn inside OverflowCount", async () => {
    const code = [
      'import { OverflowCount } from "@/components/OverflowCount";',
      'export const Raw = ({ ids }: { ids: string[] }) => <span>+{ids.length - 3}</span>;',
      'export const Spaced = ({ ids }: { ids: string[] }) => <span>+ {ids.length - 3}</span>;',
      'export const Inside = ({ ids }: { ids: string[] }) => <OverflowCount label="people" items={ids}><span>+{ids.length - 3}</span></OverflowCount>;',
    ].join("\n");

    expect(await lint(code)).toEqual([2, 3]);
  });

  it("passes a tooltip that holds a single fact from a variable", async () => {
    const code = [
      'import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";',
      'export const Count = ({ ids }: { ids: string[] }) => {',
      '  const label = `${ids.length} members`;',
      '  return <Tooltip><TooltipTrigger>x</TooltipTrigger><TooltipContent>{label}</TooltipContent></Tooltip>;',
      '};',
    ].join("\n");

    expect(await lint(code)).toEqual([]);
  });
});
