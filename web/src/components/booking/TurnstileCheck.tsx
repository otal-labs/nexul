import { useQuery } from "@tanstack/react-query";
import { useEffect, useRef } from "react";

import { InlineNotice } from "@/components/InlineNotice";

interface TurnstileApi {
  render: (box: HTMLElement, options: Record<string, unknown>) => string;
  remove: (widgetId: string) => void;
}

const scriptUrl = "https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit";

const turnstileOf = (w: Window) => (w as Window & { turnstile?: TurnstileApi }).turnstile;

const loadTurnstile = () =>
  new Promise<TurnstileApi>((resolve, reject) => {
    const loaded = turnstileOf(window);
    if (loaded) return resolve(loaded);
    const script = document.createElement("script");
    script.src = scriptUrl;
    script.async = true;
    script.onload = () => {
      const api = turnstileOf(window);
      if (api) return resolve(api);
      reject(new Error("The bot check didn't start"));
    };
    script.onerror = () => {
      script.remove();
      reject(new Error("The bot check didn't load"));
    };
    document.head.append(script);
  });

interface TurnstileCheckProps {
  siteKey: string;
  // Called with the token once the visitor passes, and with "" when that token expires or the check fails.
  onToken: (token: string) => void;
}

// Cloudflare's widget, rendered into its own box because it owns that DOM.
export const TurnstileCheck = ({ siteKey, onToken }: TurnstileCheckProps) => {
  const box = useRef<HTMLDivElement>(null);
  const script = useQuery({ queryKey: ["turnstileScript"], queryFn: loadTurnstile, staleTime: Infinity, retry: 1 });
  const api = script.data;

  useEffect(() => {
    if (!api || !box.current) return;
    const widgetId = api.render(box.current, {
      sitekey: siteKey,
      size: "flexible",
      theme: document.documentElement.classList.contains("dark") ? "dark" : "light",
      callback: onToken,
      "expired-callback": () => onToken(""),
      "error-callback": () => onToken(""),
    });
    return () => api.remove(widgetId);
  }, [api, siteKey, onToken]);

  return (
    <div className="space-y-2">
      <div ref={box} />
      {script.isError && (
        <InlineNotice title="The bot check didn't load">Turn off any blocker for challenges.cloudflare.com, then reload the page.</InlineNotice>
      )}
    </div>
  );
};
