import { Excalidraw, exportToBlob, serializeAsJSON } from "@excalidraw/excalidraw";
import "@excalidraw/excalidraw/index.css";
import type { ExcalidrawImperativeAPI, ExcalidrawInitialDataState } from "@excalidraw/excalidraw/types";
import { useState } from "react";

import type { DrawingExport } from "@/components/doc/drawing/drawing";
import { Button } from "@/components/ui/button";
import { ThemeName } from "@/enums/Theme";
import { useThemeStore } from "@/stores/themeStore";

declare global {
  interface Window {
    EXCALIDRAW_ASSET_PATH?: string;
  }
}

// The whiteboard's fonts ship with the app (vite.config.ts copies them), so drawing never asks a CDN.
window.EXCALIDRAW_ASSET_PATH = import.meta.env.DEV ? "/node_modules/@excalidraw/excalidraw/dist/prod/" : "/excalidraw/";

interface DrawingCanvasProps {
  /** The saved scene's JSON, or null for an empty board. */
  scene: string | null;
  saving: boolean;
  onSave: (drawing: DrawingExport) => void;
  onCancel: () => void;
}

// A light, padded PNG reads the same on either theme and to an agent.
async function exportDrawing(api: ExcalidrawImperativeAPI): Promise<DrawingExport> {
  const elements = api.getSceneElements();
  const appState = api.getAppState();
  const files = api.getFiles();
  const png = await exportToBlob({
    elements,
    files,
    mimeType: "image/png",
    exportPadding: 16,
    appState: { ...appState, exportBackground: true, exportWithDarkMode: false },
  });
  return { png, scene: serializeAsJSON(elements, appState, files, "local") };
}

// A scene an agent wrote by hand may not parse; the board then opens empty rather than failing the dialog.
const parseScene = (scene: string | null) => {
  try {
    return scene ? (JSON.parse(scene) as ExcalidrawInitialDataState) : null;
  } catch {
    return null;
  }
};

export const DrawingCanvas = ({ scene, saving, onSave, onCancel }: DrawingCanvasProps) => {
  const [api, setApi] = useState<ExcalidrawImperativeAPI | null>(null);
  const [empty, setEmpty] = useState(!scene);
  const dark = useThemeStore((s) => s.theme) === ThemeName.Dark;
  const save = async () => {
    if (!api) return;
    onSave(await exportDrawing(api));
  };
  return (
    <>
      <div className="min-h-0 flex-1 overflow-hidden rounded-md border border-border" data-testid="drawing-canvas">
        <Excalidraw
          excalidrawAPI={setApi}
          initialData={parseScene(scene)}
          onChange={(elements) => setEmpty(elements.every((el) => el.isDeleted))}
          theme={dark ? "dark" : "light"}
          autoFocus
          aiEnabled={false}
          UIOptions={{ canvasActions: { loadScene: false, saveToActiveFile: false, export: false, saveAsImage: false } }}
        />
      </div>
      <div className="flex justify-end gap-2">
        <Button type="button" variant="outline" size="sm" onClick={onCancel}>
          Cancel
        </Button>
        <Button type="button" size="sm" disabled={!api || empty || saving} onClick={() => void save()}>
          {saving ? "Saving" : "Save"}
        </Button>
      </div>
    </>
  );
};
