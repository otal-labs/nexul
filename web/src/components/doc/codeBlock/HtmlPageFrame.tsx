import { useLayoutEffect, useRef, useState } from "react";

import { HTML_PAGE_MIN_HEIGHT, readHtmlPageMessage } from "@nexul/client-core/htmlPage";
import { useHtmlPageDocument } from "@/hooks/HtmlPageHooks";

// Opens a link only while the reader is using the frame: a page can post on load, but can't fake the reader's click.
const readerIsInFrame = (frame: HTMLIFrameElement) =>
  document.activeElement === frame && navigator.userActivation?.isActive !== false;

// Never allow-same-origin: the page runs on an opaque origin, out of reach of the reader's session and the doc around it.
interface HtmlPageFrameProps {
  code: string;
  // maxHeight caps the frame below what the page asks for; past it the page scrolls inside.
  maxHeight?: number | undefined;
  // fullscreen lets a page take the whole screen; chat leaves it off, so a stranger's page can't pose as the app.
  fullscreen?: boolean;
}

export const HtmlPageFrame = ({ code, maxHeight, fullscreen = true }: HtmlPageFrameProps) => {
  const { data } = useHtmlPageDocument(code);
  const frameRef = useRef<HTMLIFrameElement>(null);
  const [height, setHeight] = useState(HTML_PAGE_MIN_HEIGHT);

  // At commit, because a fast page posts its first height before passive effects run.
  useLayoutEffect(() => {
    const onMessage = (event: MessageEvent) => {
      const frame = frameRef.current;
      if (!frame || event.source !== frame.contentWindow) return;
      const message = readHtmlPageMessage(event.data);
      if (message?.type === "height") setHeight(message.height);
      if (message?.type === "link" && readerIsInFrame(frame)) window.open(message.url, "_blank", "noopener,noreferrer");
    };
    window.addEventListener("message", onMessage);
    return () => window.removeEventListener("message", onMessage);
  }, []);

  if (!data) return null;
  return (
    <iframe
      ref={frameRef}
      srcDoc={data.html}
      title="HTML page"
      sandbox="allow-scripts"
      allow={fullscreen ? "fullscreen" : undefined}
      loading="lazy"
      className="block w-full border-0"
      style={{ height: Math.min(height, maxHeight ?? height), colorScheme: data.appearance }}
      contentEditable={false}
    />
  );
};
