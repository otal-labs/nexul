import { AppWindowIcon, FilePlusIcon, Maximize2Icon, PlayIcon } from "lucide-react";
import { lazy, Suspense, useState } from "react";
import { useNavigate } from "react-router";

import { HTML_PAGE_LANGUAGE } from "@nexul/client-core/htmlPage";

import { HtmlPageSourceToggle } from "@/components/doc/codeBlock/HtmlPageSourceToggle";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { useAnyProjectAreaAccess } from "@/hooks/AccessHooks";
import { useOpenCreateDoc } from "@/hooks/useCreateDocDialog";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";

const HtmlPageFrame = lazy(() =>
  import("@/components/doc/codeBlock/HtmlPageFrame").then((m) => ({ default: m.HtmlPageFrame })),
);

// Past this the page scrolls inside its frame; Open full width shows it whole.
const STREAM_MAX_HEIGHT = 560;

// The doc body the editor would write for this page: one html-page code block.
const pageDocBody = (code: string) =>
  JSON.stringify({ type: "doc", content: [{ type: "codeBlock", attrs: { language: HTML_PAGE_LANGUAGE }, content: [{ type: "text", text: code }] }] });

interface IconActionProps {
  label: string;
  onClick: () => void;
  children: React.ReactNode;
}

const IconAction = ({ label, onClick, children }: IconActionProps) => (
  <Tooltip>
    <TooltipTrigger asChild>
      <Button size="icon" variant="ghost" className="hit-area size-6 text-muted-foreground hover:text-foreground" aria-label={label} onClick={onClick}>
        {children}
      </Button>
    </TooltipTrigger>
    <TooltipContent>{label}</TooltipContent>
  </Tooltip>
);

// Runs only on the reader's click: a page may load from anywhere, and chat otherwise never tells an outside server who read it.
export const ChatHtmlPage = ({ code }: { code: string }) => {
  const [running, setRunning] = useState(false);
  const [sourceOpen, setSourceOpen] = useState(false);
  const [wide, setWide] = useState(false);
  // A conversation sits in no project, so the dialog picks one and any project's doc access offers the action.
  const canCreateDoc = useAnyProjectAreaAccess()?.("newDoc") ?? false;
  const createDoc = useOpenCreateDoc("");
  const navigate = useNavigate();
  const wsPath = useWorkspacePath();

  const saveToDoc = async () => {
    const id = await createDoc(pageDocBody(code));
    if (id) void navigate(wsPath(`/docs/${id}`));
  };

  return (
    <div className="w-[40rem] max-w-full overflow-hidden rounded-md border border-border bg-card" data-slot="chat-html-page">
      <div className="flex items-center gap-1 py-1 pr-1 pl-2.5">
        <AppWindowIcon className="size-3.5 text-muted-foreground" aria-hidden />
        <span className="mr-auto text-xs text-muted-foreground">HTML page</span>
        {!running && (
          <Button size="sm" variant="ghost" className="h-6 gap-1 px-2 text-xs" onClick={() => setRunning(true)}>
            <PlayIcon className="size-3" aria-hidden />
            Run
          </Button>
        )}
        <HtmlPageSourceToggle open={sourceOpen} onOpenChange={setSourceOpen} />
        <IconAction label="Open full width" onClick={() => setWide(true)}>
          <Maximize2Icon className="size-3.5" aria-hidden />
        </IconAction>
        {canCreateDoc && (
          <IconAction label="Save to doc" onClick={() => void saveToDoc()}>
            <FilePlusIcon className="size-3.5" aria-hidden />
          </IconAction>
        )}
      </div>
      {running && (
        <Suspense fallback={null}>
          <div className="border-t border-border px-2.5 py-2">
            <HtmlPageFrame code={code} maxHeight={STREAM_MAX_HEIGHT} />
          </div>
        </Suspense>
      )}
      {sourceOpen && (
        <pre className="max-h-80 overflow-auto border-t border-border bg-surface-2 px-2.5 py-1.5 font-mono text-xs leading-relaxed">
          <code>{code}</code>
        </pre>
      )}
      <Dialog open={wide} onOpenChange={setWide}>
        <DialogContent className="bg-popover sm:max-w-[min(72rem,calc(100%-2rem))]">
          <DialogHeader>
            <DialogTitle>HTML page</DialogTitle>
            <DialogDescription className="sr-only">The message's page at full width.</DialogDescription>
          </DialogHeader>
          <Suspense fallback={null}>
            <div className="overflow-hidden rounded-md border border-border px-2.5 py-2">
              <HtmlPageFrame code={code} />
            </div>
          </Suspense>
        </DialogContent>
      </Dialog>
    </div>
  );
};
