import { Editor } from "@tiptap/core";
import { expect, it } from "vitest";

import mirrored from "@nexul/client-core/testdata/mirrored.json";

import { readBody } from "@/components/doc/bodyLimit";
import { buildEditorExtensions } from "@/components/doc/mention/editorExtensions";
import { parseBodyToJSON } from "@/utils/RichtextUtility";

it.each(mirrored.editorSizes)("$name takes the bytes the server counts for it", ({ body, size }) => {
  const editor = new Editor({ extensions: buildEditorExtensions({ attachTo: null, stage: null }) });
  editor.commands.setContent(parseBodyToJSON(body));
  expect(readBody(editor.state.doc).bytes).toBe(size);
  editor.destroy();
});
