const { defineConfig } = require("eslint/config");
const expoConfig = require("eslint-config-expo/flat");

// Metro has no path to the SDK, so the app takes the event catalog's types and never its code; tests may read its fixtures.
const sdkTypesOnly = { name: "@otal-labs/nexul-sdk/events", message: "Import the event catalog with `import type`.", allowTypeImports: true };
const noElse = { selector: "IfStatement[alternate]", message: "Early return, no else." };
const noBarrel = { selector: "ExportAllDeclaration", message: "No barrels. Import by full path." };
const javaLocale = {
  selector: "MemberExpression[property.name=/^(localeCompare|toLocaleDateString|toLocaleTimeString)$/]",
  message: "Hermes on Android makes a Java collator or formatter for every call: ascending() in @/lib/order, or a format in @/lib/time.",
};
const feedHandler = {
  selector: "JSXOpeningElement[name.name=/Feed$/] > JSXAttribute[name.name=/^on(?!Refresh)/] > JSXExpressionContainer > ArrowFunctionExpression",
  message: "A Feed hands this to every memo row, and a new function draws them all again: useCallback.",
};
const arbitraryTextSize = String.raw`/(^|[\s"'\x60:])text-\[\d+(\.\d+)?(px|rem)\]/`;
const typeScaleMessage = "Use a step of the type scale in global.css (text-micro, text-row, text-body…), not an arbitrary text size.";
const buttonClassName = String.raw`JSXOpeningElement[name.name=/^(Button|ActionButton|LockedActionButton)$/] > JSXAttribute[name.name="className"]`;
const opacityClass = String.raw`/(^|[\s"'\x60:])opacity-/`;
const opacityMessage = "Button draws its disabled look without fill in muted-foreground; a lower opacity drops the label near 1.5:1.";

// A colour reaches the phone through a token (global.css, read with useCSSVariable), never a literal.
const colourClass = String.raw`/(^|[\s"'\x60:])(bg|text|border|ring|fill|stroke|from|to|via|outline|shadow|decoration|caret|accent)-\[(#|rgb|hsl|oklch|color-mix)/`;
const colourLiteral = String.raw`/#[0-9a-fA-F]{3,8}\b|\b(rgba?|hsla?|oklch|oklab|lab|lch|hwb)\(\s*[\d.]/`;
const colourClassMessage = "Use a token class (bg-card, text-muted-foreground…), not an arbitrary colour (practices/design-language.md#phone-tokens-and-type).";
const colourLiteralMessage = "Use a token through useCSSVariable, not a literal colour (practices/design-language.md#phone-tokens-and-type).";
const styleColour = (scope) => [
  { selector: `${scope} Property > Literal[value=${colourLiteral}]`, message: colourLiteralMessage },
  { selector: `${scope} Property > TemplateLiteral > TemplateElement[value.raw=${colourLiteral}]`, message: colourLiteralMessage },
];
const colourSyntax = [
  { selector: `Literal[value=${colourClass}]`, message: colourClassMessage },
  { selector: `TemplateElement[value.raw=${colourClass}]`, message: colourClassMessage },
  ...styleColour(`JSXAttribute[name.name="style"]`),
  ...styleColour(`CallExpression[callee.object.name="StyleSheet"][callee.property.name="create"]`),
  { selector: `JSXAttribute[name.name=/^(fill|stroke|color|stopColor)$/] Literal[value=${colourLiteral}]`, message: colourLiteralMessage },
];

module.exports = defineConfig([
  expoConfig,
  {
    // eslint-plugin-react's "detect" calls context.getFilename, which ESLint 10 removed.
    settings: { react: { version: require("react/package.json").version } },
  },
  {
    rules: { "no-restricted-imports": ["error", { paths: [sdkTypesOnly] }] },
  },
  {
    files: ["**/*.test.ts", "**/*.test.tsx"],
    rules: { "no-restricted-imports": "off" },
  },
  // Rule 7: early return, no else. Rule 8: no console.log in production code.
  {
    rules: {
      "no-console": ["error", { allow: ["warn", "error"] }],
      "no-restricted-syntax": ["error", noElse, noBarrel],
    },
  },
  // Sizes come from the type scale in global.css, colours from its tokens.
  {
    files: ["src/**/*.{ts,tsx}"],
    rules: {
      "no-restricted-syntax": ["error", noElse, noBarrel, javaLocale, feedHandler, ...colourSyntax,
        { selector: `Literal[value=${arbitraryTextSize}]`, message: typeScaleMessage },
        { selector: `TemplateElement[value.raw=${arbitraryTextSize}]`, message: typeScaleMessage },
        { selector: `${buttonClassName} Literal[value=${opacityClass}]`, message: opacityMessage },
        { selector: `${buttonClassName} TemplateElement[value.raw=${opacityClass}]`, message: opacityMessage },
      ],
    },
  },
  {
    files: ["**/*.test.ts", "**/*.test.tsx"],
    rules: { "no-console": "off" },
  },
  {
    ignores: ["android/*", "ios/*", ".expo/*", "coverage/*", "src/uniwind-types.d.ts"],
  },
]);
