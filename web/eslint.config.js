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
// A class with any variants but a child selector ([&_svg]:, *:), and the step it draws at.
const sizeClasses = /(?:^|\s)((?:[\w@/.=()\[\]-]+:)*)(min-)?(size|h|w)-(\d+(?:\.5)?)(?=\s|$)/g;
const smallStep = (step) => Number(step) >= 3 && Number(step) <= 10;
const literalValue = (attr) => attr?.value?.type === "JSXExpressionContainer" ? attr.value.expression.value : attr?.value?.value;
const attribute = (node, name) => node.attributes.find((attr) => attr.type === "JSXAttribute" && attr.name.name === name);

// Every string a className can hold, following constants and helpers of the same file; a string under a condition is marked so.
const classStrings = (context, node, conditional = false, seen = new Set()) => {
  if (!node || typeof node.type !== "string") return [];
  if (node.type === "Literal") return typeof node.value === "string" ? [{ text: node.value, conditional }] : [];
  if (node.type === "TemplateElement") return [{ text: node.value.cooked ?? "", conditional }];
  if (node.type === "Property") return [...classStrings(context, node.key, true, seen), ...classStrings(context, node.value, conditional, seen)];
  if (node.type === "Identifier") {
    const variable = context.sourceCode.getScope(node).references.find((ref) => ref.identifier === node)?.resolved;
    if (!variable || seen.has(variable)) return [];
    seen.add(variable);
    return variable.defs.flatMap((def) => def.type === "Variable" ? classStrings(context, def.node.init, conditional, seen) : def.type === "FunctionName" ? classStrings(context, def.node.body, conditional, seen) : []);
  }
  const branches = { LogicalExpression: ["left", "right"], ConditionalExpression: ["consequent", "alternate"] }[node.type] ?? [];
  return Object.entries(node).flatMap(([key, value]) => key === "parent" || key === "test" ? [] : (Array.isArray(value) ? value : [value]).flatMap((child) => classStrings(context, child, conditional || branches.includes(key), seen)));
};

// A colour reaches a page through a token; a file that holds a palette by design is listed with why.
const colourClass = String.raw`/(^|[\s"'\x60:])(bg|text|border|ring|fill|stroke|from|to|via|outline|shadow|decoration|caret|accent)-\[(#|rgb|hsl|oklch|color-mix)/`;
const colourLiteral = String.raw`/#[0-9a-fA-F]{3,8}\b|\b(rgba?|hsla?|oklch|oklab|lab|lch|hwb)\(\s*[\d.]/`;
const colourClassMessage = "Use a token class (bg-card, text-muted-foreground…), not an arbitrary colour; a mix the design needs is a utility in index.css (practices/design-language.md#tokens).";
const colourLiteralMessage = "Use a token (var(--brand), a token class), not a literal colour (practices/design-language.md#tokens).";
const colourSyntax = [
  { selector: `Literal[value=${colourClass}]`, message: colourClassMessage },
  { selector: `TemplateElement[value.raw=${colourClass}]`, message: colourClassMessage },
  { selector: `JSXAttribute[name.name="style"] Property > Literal[value=${colourLiteral}]`, message: colourLiteralMessage },
  { selector: `JSXAttribute[name.name="style"] Property > TemplateLiteral > TemplateElement[value.raw=${colourLiteral}]`, message: colourLiteralMessage },
  { selector: `JSXAttribute[name.name=/^(fill|stroke|color|stopColor|floodColor)$/] Literal[value=${colourLiteral}]`, message: colourLiteralMessage },
];
const paletteFiles = {
  "src/components/settings/ColorPanel.tsx": "the colour picker: its swatches and hue field are the colours on offer",
  "src/components/doc/collab/PointerOverlay.tsx": "a collaborator's cursor in their own presence hue",
  "src/components/ProviderMarks.tsx": "third-party logos in their owners' brand colours",
  "src/components/board/ticketTypeColor.tsx": "an owner's label and ticket type hues",
};

// jsdom loads no stylesheet, so a class assertion checks markup, not what a person sees.
const classAssertionMessage = "Assert what a person perceives (role, accessible name, data-state, aria-*), or delete a test that only restates markup (clean-test-mode delete rubric).";
const classAssertions = [
  { selector: `CallExpression[callee.property.name="toHaveClass"]`, message: classAssertionMessage },
  { selector: `MemberExpression[property.name="className"]:not(AssignmentExpression > MemberExpression.left)`, message: classAssertionMessage },
  { selector: `CallExpression[callee.name="expect"] CallExpression[callee.property.name="contains"][callee.object.property.name="classList"]`, message: classAssertionMessage },
];

const smallButtonHitArea = {
  meta: { type: "problem", schema: [] },
  create: (context) => ({
    JSXOpeningElement: (node) => {
      if (node.name.type !== "JSXIdentifier" || !/^[a-z]/.test(node.name.name)) return;
      if (node.name.name !== "button" && literalValue(attribute(node, "role")) !== "button") return;
      if (coarseSlots.has(literalValue(attribute(node, "data-slot")))) return;
      const strings = classStrings(context, attribute(node, "className")?.value);
      const classes = strings.flatMap(({ text, conditional }) => [...text.matchAll(sizeClasses)].map(([, variants, min, axis, step]) => ({ variants, min, axis, step, conditional })));
      const small = classes.filter(({ min, axis, step }) => !min && axis !== "w" && smallStep(step));
      if (small.length === 0) return;
      if (strings.some(({ text, conditional }) => !conditional && /(?:^|\s)hit-area(?=\s|$)/.test(text))) return;
      // On touch each axis drawn small must reach 44px: size- covers both, h- or min-h- the height, w- or min-w- the width.
      const coarse = (axes) => classes.some(({ variants, axis, step, conditional }) => !conditional && variants === "pointer-coarse:" && axes.includes(axis) && Number(step) >= 11);
      const narrow = small.some(({ axis }) => axis === "size");
      if (coarse(["size", "h"]) && (!narrow || coarse(["size", "w"]))) return;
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

// A key that changes with every save rebuilds the form under it, and what someone is typing there is gone.
const keyedByContent = {
  selector: `JSXOpeningElement[name.name="form"] > JSXAttribute[name.name="key"], JSXAttribute[name.name="key"] :matches(MemberExpression[property.name=/^(updated_at|settings_version|body|summary|edited|config_schema|config_values|mention_chip_template)$/]:not(MemberExpression > MemberExpression.object), CallExpression[callee.object.name="JSON"])`,
  message: "Don't key by a record's content: anyone's save would drop unsaved typing. Use useDraftText for one text field, useRecordForm for a form.",
};
// Defaults are read once, so a record edited over them saves back what it was when the form opened.
const seededOnce = {
  meta: { type: "problem", schema: [] },
  create: (context) => ({
    [`CallExpression[callee.name="useForm"] > ObjectExpression > Property[key.name="defaultValues"]:matches(:has(MemberExpression), :has(CallExpression), [value.type="Identifier"])`]: (node) =>
      context.report({
        node,
        message: "A form over a stored record goes through useRecordForm, so what its person left alone follows other people's changes. A form that creates, or merges its edits as it saves, is listed in seededOnceForms with why.",
      }),
  }),
};
const createsForms = "creates a record: its defaults are a first suggestion";
const mergesForms = "puts its person's edits onto the latest record as it saves";
const autoSaveForms = "writes each change at once through useAutoSaveForm";
const innerForms = "edits a part of the form around it, which saves";
const seededOnceForms = {
  "src/components/agent/PlayEditor.tsx": mergesForms,
  "src/components/autoplay/AutoPlayEditor.tsx": mergesForms,
  "src/components/stack/StackEnvironmentForm.tsx": mergesForms,
  "src/components/stack/BranchDeployRuleOverridesForm.tsx": mergesForms,
  "src/components/pipeline/PipelineDialog.tsx": mergesForms,
  "src/components/automation/AutomationRunDialog.tsx": "starts a run and saves nothing: its defaults are a first suggestion",
  "src/components/calendar/CallNotesForm.tsx": "names the notes it was written over, and the server refuses a save over newer ones",
  "src/components/settings/PairingDefaultsForm.tsx": autoSaveForms,
  "src/components/settings/ProjectLinkForm.tsx": autoSaveForms,
  "src/components/play/HarnessPickerPill.tsx": innerForms,
  "src/components/play/RunWhereSection.tsx": innerForms,
  "src/components/dns/ExposeServiceDialog.tsx": createsForms,
  "src/components/dns/InstanceRecordForm.tsx": createsForms,
  "src/components/dns/ProxyEntryPathForm.tsx": createsForms,
  "src/components/dns/TunnelDeployStep.tsx": createsForms,
  "src/components/dns/TunnelHostnameStep.tsx": createsForms,
  "src/components/memory/MemoryProposalCard.tsx": createsForms,
  "src/components/settings/ManualConnectorDialog.tsx": createsForms,
  "src/components/setup/SetupCodeForm.tsx": createsForms,
  "src/components/stack/StackDeployButton.tsx": createsForms,
  "src/components/topology/AddNodeDialog.tsx": createsForms,
  "src/components/wizard/BranchRulesForm.tsx": createsForms,
  "src/components/wizard/WizardEnvStep.tsx": createsForms,
  "src/components/wizard/NewServiceSettingsStep.tsx": createsForms,
  "src/components/wizard/TemplateSettingsStep.tsx": createsForms,
  "src/components/wizard/WizardServiceStep.tsx": createsForms,
};
// Holding a key repeats it, and a handler runs whatever the disabled button beside it says.
const enterSubmits = {
  meta: { type: "problem", schema: [] },
  create: (context) => ({
    [`:matches(BinaryExpression[left.property.name="key"][right.value="Enter"], CallExpression[callee.name="isSendShortcut"])`]: (node) => {
      if (context.sourceCode.getText().includes("useOneAtATime(")) return;
      context.report({ node, message: "A held Enter submits again and again: run the submit through useOneAtATime, or list the file in enterKeyFiles with why it can't." });
    },
  }),
};
const picksOption = "Enter picks the highlighted option";
const endsEdit = "Enter closes the field, which can't take another";
const enterKeyFiles = {
  "src/components/FormCombobox.tsx": picksOption,
  "src/components/command/CommandPaletteBody.tsx": picksOption,
  "src/components/doc/mention/MentionSuggestions.tsx": picksOption,
  "src/components/doc/slashCommand/SlashCommandMenu.tsx": picksOption,
  "src/components/model/ModelPickerPanel.tsx": picksOption,
  "src/components/settings/ColorPanel.tsx": picksOption,
  "src/components/board/TicketCard.tsx": "Enter opens the ticket",
  "src/components/board/TicketCardDueMenu.tsx": endsEdit,
  "src/components/settings/StatusRow.tsx": endsEdit,
  "src/components/settings/TicketTypeRow.tsx": endsEdit,
  "src/components/ticket/TicketDueRow.tsx": endsEdit,
  "src/components/ticket/TicketFieldRow.tsx": endsEdit,
  "src/components/TitleTextarea.tsx": endsEdit,
  "src/lib/composing.ts": "only names the shortcut; the rule looks at whoever asks for it",
  "src/components/memory/MemoryWhenToUse.tsx": "Enter does nothing",
  "src/components/play/PlayNeedsField.tsx": "Enter adds a label to the form, once each",
  "src/components/settings/ComputerLabels.tsx": "the field is disabled while a label saves, and a label is added once",
  "src/components/settings/MentionChipField.tsx": "Enter presses the form's submit button, which is disabled while saving",
  "src/components/chat/ChatComposer.tsx": "sending clears the field, and an empty one sends nothing",
  "src/components/play/QuestionCard.tsx": "stops while its answer is pending",
  "src/components/questions/QuestionForm.tsx": "stops while its answer is busy",
  "src/components/doc/CreateDocForm.tsx": "submits through FormDialog, which takes one at a time",
  "src/components/ticket/CreateTicketForm.tsx": "submits through FormDialog, which takes one at a time",
};
// The library gives resetOptions to every reset, so a Discard under it kept what it should drop.
const bareResetOptions = { selector: 'Property[key.name="resetOptions"]', message: "Use useRecordForm (hooks/useRecordForm.ts): its Discard drops the edits." };
const bareValues = { selector: 'CallExpression[callee.name="useForm"] > ObjectExpression > Property[key.name="values"]', message: "Use useRecordForm (hooks/useRecordForm.ts): someone else's save keeps what is being typed." };
const srcSyntax = [noElse, noBarrel, bareResetOptions, bareValues, keyedByContent, titleList, tooltipList, rawOverflowCount, ...buttonDisabledOpacity, ...classRules.flatMap(({ pattern, message }) => [
  { selector: `Literal[value=${pattern}]`, message },
  { selector: `TemplateElement[value.raw=${pattern}]`, message },
])];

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
      "no-restricted-syntax": ["error", ...srcSyntax],
    },
  },
  {
    files: ["src/**/*.{ts,tsx}"],
    ignores: [...Object.keys(paletteFiles), "**/*.test.{ts,tsx}"],
    rules: { "no-restricted-syntax": ["error", ...srcSyntax, ...colourSyntax] },
  },
  {
    files: ["src/**/*.test.{ts,tsx}"],
    rules: { "no-restricted-syntax": ["error", ...srcSyntax, ...classAssertions] },
  },
  {
    files: ["src/**/*.{ts,tsx}"],
    ignores: [...Object.keys(seededOnceForms), "**/*.test.{ts,tsx}"],
    plugins: { forms: { rules: { "seeded-once": seededOnce } } },
    rules: { "forms/seeded-once": "error" },
  },
  {
    files: ["src/**/*.tsx"],
    ignores: [...Object.keys(enterKeyFiles), "**/*.test.tsx"],
    plugins: { keys: { rules: { "enter-submits-once": enterSubmits } } },
    rules: { "keys/enter-submits-once": "error" },
  },
  // shadcn primitives are CLI-generated and export their variants beside the component.
  {
    files: ["src/components/ui/**"],
    rules: { "react-refresh/only-export-components": "off" },
  },
);
