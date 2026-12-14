import js from "@eslint/js";
import tanstackQuery from "@tanstack/eslint-plugin-query";
import reactHooks from "eslint-plugin-react-hooks";
import reactRefresh from "eslint-plugin-react-refresh";
import tseslint from "typescript-eslint";

const classRules = [
  {
    pattern: String.raw`/(^|[\s"'\x60:])text-\[\d+(\.\d+)?(px|rem)\]/`,
    message: "Use a step of the type scale (text-micro, text-xs, text-row, text-sm…), not an arbitrary text size.",
  },
  {
    pattern: String.raw`/(^|[\s"'\x60:])font-\[\d+\]/`,
    message: "Use a named font weight (font-book, font-medium…), not an arbitrary one.",
  },
  {
    pattern: String.raw`/(^|[\s"'\x60])focus-visible:(ring|outline)/`,
    message: "The global :focus-visible outline overrides this; drop it, or use quiet-focus or inset-focus.",
  },
];

const noElse = { selector: "IfStatement[alternate]", message: "Early return, no else." };
const noBarrel = { selector: "ExportAllDeclaration", message: "No barrels. Import by full path." };

const buttonClassName = String.raw`JSXOpeningElement[name.name=/^(Button|ActionButton|LockedActionButton)$/] > JSXAttribute[name.name="className"]`;
const disabledOpacity = String.raw`/(^|[\s"'\x60:])disabled:opacity-/`;
const disabledOpacityMessage = "Button already draws its disabled look in muted-foreground; a lower opacity drops the label near 3.5:1.";
const buttonDisabledOpacity = [
  { selector: `${buttonClassName} Literal[value=${disabledOpacity}]`, message: disabledOpacityMessage },
  { selector: `${buttonClassName} TemplateElement[value.raw=${disabledOpacity}]`, message: disabledOpacityMessage },
];

// A DOM element's title is a tooltip, which a touch screen never shows; a component's title prop (a visible heading) is not.
const titleList = {
  selector: String.raw`JSXOpeningElement[name.name=/^[a-z]/] > JSXAttribute[name.name="title"] CallExpression[callee.property.name="join"]`,
  message: "A touch screen shows no title, so a list never lives only in one: show it, or put it behind OverflowCount (components/OverflowCount.tsx).",
};
// A tooltip opens on hover and keyboard focus only, so it is a title by another name.
const tooltipList = {
  selector: String.raw`JSXElement[openingElement.name.name="TooltipContent"] > JSXExpressionContainer CallExpression[callee.property.name="join"]`,
  message: "A touch screen never opens a tooltip, so a list never lives only in one: show it, or put it behind OverflowCount (components/OverflowCount.tsx).",
};
// A "+" before a subtraction is a count of what did not fit; inside OverflowCount it is that count's own face.
const rawOverflowCount = {
  selector: String.raw`JSXText[value=/\+\s*$/]:not(JSXElement[openingElement.name.name="OverflowCount"] JSXText) + JSXExpressionContainer[expression.type="BinaryExpression"][expression.operator="-"]`,
  message: "A count of hidden items is OverflowCount (components/OverflowCount.tsx): it lists them in a popover on a tap.",
};

// The 44px touch area in index.css reaches a hand-built button only through hit-area or a data-slot from its list.
const coarseSlots = new Set(["button", "select-trigger", "checkbox", "switch", "radio-group-item", "tabs-trigger", "toggle", "toggle-group-item"]);
const drawnSmall = /(?:^|[\s"'\x60])(?:size|h)-(?:[3-9](?:\.5)?|10)(?=[\s"'\x60]|$)/;
const carriesHitArea = /(?:^|[\s"'\x60])hit-area(?=[\s"'\x60]|$)/;
const coarseSizes = /(?:^|[\s"'\x60])pointer-coarse:(?:min-)?(?:size|h)-(\d+)/g;
const attribute = (node, name) => node.attributes.find((attr) => attr.type === "JSXAttribute" && attr.name.name === name);
const smallButtonHitArea = {
  meta: { type: "problem", schema: [] },
  create: (context) => ({
    JSXOpeningElement: (node) => {
      if (node.name.type !== "JSXIdentifier" || !/^[a-z]/.test(node.name.name)) return;
      if (node.name.name !== "button" && attribute(node, "role")?.value?.value !== "button") return;
      if (coarseSlots.has(attribute(node, "data-slot")?.value?.value)) return;
      const className = attribute(node, "className");
      if (!className) return;
      const text = context.sourceCode.getText(className);
      if (!drawnSmall.test(text) || carriesHitArea.test(text)) return;
      if ([...text.matchAll(coarseSizes)].some(([, step]) => Number(step) >= 11)) return;
      context.report({ node, message: "A button drawn under 44px takes no touch area: add hit-area, or draw it at pointer-coarse:size-11 (practices/design-language.md:476)." });
    },
  }),
};

const containsJoin = (node) =>
  node?.type === "CallExpression" && node.callee.property?.name === "join"
  || Object.entries(node ?? {}).some(([key, value]) => key !== "parent" && (Array.isArray(value) ? value : [value]).some((child) => typeof child?.type === "string" && containsJoin(child)));

// The selector above sees only a join written in the tooltip; this one follows a variable to where it was joined.
const tooltipJoinedVariable = {
  meta: { type: "problem", schema: [] },
  create: (context) => ({
    [`JSXElement[openingElement.name.name="TooltipContent"] > JSXExpressionContainer Identifier`]: (node) => {
      const variable = context.sourceCode.getScope(node).references.find((ref) => ref.identifier === node)?.resolved;
      if (!variable?.defs.some((def) => def.node.type === "VariableDeclarator" && containsJoin(def.node.init))) return;
      context.report({ node, message: tooltipList.message });
    },
  }),
};

export default tseslint.config(
  { ignores: ["dist", "coverage"] },
  js.configs.recommended,
  ...tseslint.configs.recommended,
  ...tanstackQuery.configs["flat/recommended"],
  {
    files: ["**/*.{ts,tsx}"],
    plugins: {
      "react-hooks": reactHooks,
      "react-refresh": reactRefresh,
    },
    rules: {
      ...reactHooks.configs.recommended.rules,
      "react-refresh/only-export-components": [
        "warn",
        { allowConstantExport: true },
      ],
    },
  },
  // Rule 7: early return, no else. Rule 8: no console in production code.
  {
    files: ["**/*.{ts,tsx}"],
    rules: {
      "no-console": ["error", { allow: ["warn", "error"] }],
      "no-restricted-syntax": ["error", noElse, noBarrel],
    },
  },
  {
    files: ["**/*.test.{ts,tsx}", "**/test/**", "**/testutil/**"],
    rules: { "no-console": "off" },
  },
  // Sizes come from the type scale in index.css, the global :focus-visible outline is the one indicator, and no list hides in a title.
  {
    files: ["src/**/*.{ts,tsx}"],
    plugins: { touch: { rules: { "tooltip-joined-variable": tooltipJoinedVariable, "small-button-hit-area": smallButtonHitArea } } },
    rules: {
      "touch/tooltip-joined-variable": "error",
      "touch/small-button-hit-area": "error",
      "no-restricted-syntax": ["error", noElse, noBarrel, titleList, tooltipList, rawOverflowCount, ...buttonDisabledOpacity, ...classRules.flatMap(({ pattern, message }) => [
        { selector: `Literal[value=${pattern}]`, message },
        { selector: `TemplateElement[value.raw=${pattern}]`, message },
      ])],
    },
  },
  // shadcn primitives are CLI-generated and export their variants beside the component.
  {
    files: ["src/components/ui/**"],
    rules: { "react-refresh/only-export-components": "off" },
  },
);
