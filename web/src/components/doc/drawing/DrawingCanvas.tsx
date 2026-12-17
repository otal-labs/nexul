import { Excalidraw, exportToBlob, serializeAsJSON } from "@excalidraw/excalidraw";
import "@excalidraw/excalidraw/index.css";
import type { ExcalidrawImperativeAPI, ExcalidrawInitialDataState } from "@excalidraw/excalidraw/types";
import { useMemo, useState } from "react";

import { dropBlockedUnload, inlineRasterFiles, MAX_SCENE_ELEMENTS, readScene, safeElements, type DrawingExport } from "@/components/doc/drawing/drawing";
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
dropBlockedUnload(window, document as Document & Parameters<typeof dropBlockedUnload>[1]);

interface DrawingCanvasProps {
  /** The saved scene's JSON, or null for an empty board. */
  scene: string | null;
  saving: boolean;
  onSave: (drawing: DrawingExport) => void;
  onCancel: () => void;
}

// A light, padded PNG reads the same on either theme and to an agent.
async function exportDrawing(api: ExcalidrawImperativeAPI): Promise<DrawingExport> {
  const elements = safeElements(api.getSceneElements());
  const appState = api.getAppState();
  const files = inlineRasterFiles(api.getFiles());
  const png = await exportToBlob({
    elements,
    files,
    mimeType: "image/png",
    exportPadding: 16,
    appState: { ...appState, exportBackground: true, exportWithDarkMode: false },
  });
  return { png, scene: serializeAsJSON(elements, appState, files, "local") };
}

export const DrawingCanvas = ({ scene, saving, onSave, onCancel }: DrawingCanvasProps) => {
  const [api, setApi] = useState<ExcalidrawImperativeAPI | null>(null);
  const [empty, setEmpty] = useState(!scene);
  const dark = useThemeStore((s) => s.theme) === ThemeName.Dark;
  const opened = useMemo(() => readScene(scene), [scene]);
  const save = async () => {
    if (!api) return;
    onSave(await exportDrawing(api));
  };
  const cancel = (
    <Button type="button" variant="outline" size="sm" onClick={onCancel}>
      Cancel
    </Button>
  );
  if (opened === "too-large") {
    return (
      <>
        <p role="alert" className="text-sm text-muted-foreground">
          This drawing has over {MAX_SCENE_ELEMENTS.toLocaleString()} shapes, too many to open here.
        </p>
        <div className="flex justify-end">{cancel}</div>
      </>
    );
  }
  return (
    <>
      <div className="min-h-0 flex-1 overflow-hidden rounded-md border border-border" data-drawing-frame data-testid="drawing-canvas">
        <Excalidraw
          excalidrawAPI={setApi}
          initialData={opened as ExcalidrawInitialDataState | null}
          validateEmbeddable={false}
          onChange={(elements) => setEmpty(elements.every((el) => el.isDeleted))}
          theme={dark ? "dark" : "light"}
          autoFocus
          aiEnabled={false}
          UIOptions={{ canvasActions: { loadScene: false, saveToActiveFile: false, export: false, saveAsImage: false } }}
        />
      </div>
      <div className="flex justify-end gap-2">
        {cancel}
        <Button type="button" size="sm" disabled={!api || empty || saving} onClick={() => void save()}>
          {saving ? "Saving" : "Save"}
        </Button>
      </div>
    </>
  );
};
