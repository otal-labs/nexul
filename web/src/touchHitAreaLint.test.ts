// @vitest-environment node
import { ESLint } from "eslint";
import { beforeAll, describe, expect, it } from "vitest";

const lint = async (code: string) => {
  const [result] = await new ESLint().lintText(code, { filePath: "src/components/Probe.tsx" });
  return result!.messages.filter((m) => m.ruleId === "touch/small-button-hit-area").map((m) => m.line);
};

// ESLint's first run loads its config and plugins, which under a loaded run pushed the first case past 5s; paying it here keeps each case's budget for its own lint.
beforeAll(async () => {
  await lint("");
}, 60_000);

describe("the small-button hit-area lint rule", () => {
  it("fails a hand-built button or role=button drawn under 44px without a touch area", async () => {
    const code = [
      'import { cn } from "@/lib/utils";',
      'export const Bare = () => <button className="size-6" />;',
      'export const Tall = () => <button className="flex h-8 px-2" />;',
      'export const Half = () => <button className="size-3.5" />;',
      'export const Joined = ({ on }: { on: boolean }) => <button className={["h-7", on && "bg-accent"].join(" ")} />;',
      'export const Role = () => <div role="button" className="h-6" />;',
      'export const OtherSlot = () => <button data-slot="emoji" className="size-7" />;',
      'export const SmallCoarse = () => <button className="h-6 pointer-coarse:h-9" />;',
      'export const NearMiss = () => <button className="hit-area-x size-6" />;',
      'export const MinHeight = () => <button className="min-h-8 size-6" />;',
      'const chipClass = "inline-flex h-9 px-3";',
      'export const FromConstant = () => <button className={chipClass} />;',
      'const chip = (on: boolean) => cn("inline-flex h-9", on && "bg-accent");',
      'export const FromHelper = ({ on }: { on: boolean }) => <button className={chip(on)} />;',
      'export const AtBreakpoint = () => <button className="sm:size-6" />;',
      'export const TallerOnly = () => <button className="size-6 pointer-coarse:h-11" />;',
      'export const RoleInBraces = () => <div role={"button"} className="h-6" />;',
      'export const SometimesHit = ({ on }: { on: boolean }) => <button className={cn("size-6", on && "hit-area")} />;',
      'export const SometimesHitTernary = ({ on }: { on: boolean }) => <button className={on ? "hit-area size-6" : "size-6"} />;',
      'function sizeOf() { return "size-6"; }',
      'export const FromFunction = () => <button className={sizeOf()} />;',
      'export const ObjectKey = ({ on }: { on: boolean }) => <button className={cn("size-6", { "hit-area": on })} />;',
      'export const Template = ({ tone }: { tone: string }) => <button className={`size-6 ${tone}`} />;',
    ].join("\n");

    expect(await lint(code)).toEqual([2, 3, 4, 5, 6, 7, 8, 9, 10, 12, 14, 15, 16, 17, 18, 19, 21, 22, 23]);
  });

  it("passes a button with hit-area, a coarse size of 11 or more, a coarse data-slot, or a drawn size of 44px", async () => {
    const code = [
      'export const Hit = () => <button className="hit-area size-6" />;',
      'export const Coarse = () => <button className="h-8 pointer-coarse:h-11" />;',
      'export const CoarseSize = () => <button className="size-8 pointer-coarse:size-12" />;',
      'export const Slot = () => <button data-slot="button" className="size-6" />;',
      'export const Big = () => <button className="h-11 h-full size-12" />;',
      'export const Span = () => <span className="size-6" />;',
      'export const Component = ({ className }: { className: string }) => <span className={className} />;',
      'export const Custom = () => <Component className="size-6" />;',
      'export const Wide = () => <button className="h-8 w-full pointer-coarse:h-11" />;',
      'export const BothAxes = () => <button className="size-6 pointer-coarse:h-11 pointer-coarse:w-11" />;',
      'export const ChildIcon = () => <button className="h-11 [&_svg]:size-4 *:size-3" />;',
      'const big = "hit-area inline-flex h-8";',
      'export const HitFromConstant = () => <button className={big} />;',
      'export const SlotInBraces = () => <button data-slot={"button"} className="size-6" />;',
    ].join("\n");

    expect(await lint(code)).toEqual([]);
  });
});
