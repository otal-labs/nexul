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
    rules: {
      "no-restricted-syntax": ["error", noElse, noBarrel, titleList, tooltipList, ...buttonDisabledOpacity, ...classRules.flatMap(({ pattern, message }) => [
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
