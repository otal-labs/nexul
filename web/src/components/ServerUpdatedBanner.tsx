import { RefreshCw, X } from "lucide-react";

import { Button } from "@/components/ui/button";
import { useServerStartPoll } from "@/hooks/VersionHooks";
import { type ServerStart, useServerUpdateStore } from "@/stores/serverUpdateStore";

export const ServerUpdatedBanner = () => {
  const version = useServerUpdateStore((s) => s.pendingVersion);
  const starting = useServerUpdateStore((s) => s.starting);
  const dismiss = useServerUpdateStore((s) => s.dismiss);
  useServerStartPoll(starting !== null);

  if (starting !== null) return <ServerStartingBanner starting={starting} />;
  if (version === null) return null;

  return (
    <div
      role="status"
      aria-live="polite"
      className="animate-in fade-in-0 slide-in-from-top-1 flex flex-wrap items-center gap-x-3 gap-y-2 border-b border-border bg-card px-3 py-2.5 duration-200 ease-out"
    >
      <RefreshCw className="size-4 shrink-0 text-info" aria-hidden />
      <p className="min-w-0 flex-1 basis-40 text-sm">
        Nexul updated to <span className="font-mono tabular-nums">{version}</span>. Reload to use it.
      </p>
      <div className="flex items-center gap-1">
        <Button size="sm" onClick={() => window.location.reload()}>
          Reload
        </Button>
        <Button size="icon" variant="ghost" className="size-8" aria-label="Dismiss" title="Dismiss" onClick={dismiss}>
          <X className="size-4" aria-hidden />
        </Button>
      </div>
    </div>
  );
};

const ServerStartingBanner = ({ starting }: { starting: ServerStart }) => {
  // Copying the database before the first change, and compacting and starting after the last, have no count to show.
  const busy = starting.done === 0 || starting.done === starting.total;
  return (
    <div role="status" aria-live="polite" className="animate-in fade-in-0 slide-in-from-top-1 border-b border-border bg-card px-3 py-2.5 duration-200 ease-out">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <RefreshCw className="size-4 shrink-0 animate-spin text-info motion-reduce:animate-none" aria-hidden />
        <p className="min-w-0 flex-1 basis-40 text-sm">
          {starting.total > 0 ? (
            <>
              Nexul is updating to <span className="font-mono tabular-nums">{starting.version}</span>.
            </>
          ) : (
            "Nexul is restarting."
          )}{" "}
          <span className={busy ? "shimmer-text" : "text-muted-foreground"}>{starting.step}</span>
        </p>
      </div>
      {starting.total > 0 && (
        <div
          role="progressbar"
          aria-label="Server start"
          aria-valuemin={0}
          aria-valuemax={starting.total}
          aria-valuenow={starting.done}
          className="mt-2 h-1 overflow-hidden rounded-full bg-muted"
        >
          <div className="h-full bg-brand transition-[width] duration-300 ease-standard" style={{ width: `${(100 * starting.done) / starting.total}%` }} />
        </div>
      )}
      {starting.total === 0 && (
        <div role="progressbar" aria-label="Server start" className="mt-2 h-1 overflow-hidden rounded-full bg-muted">
          <div className="busy-bar h-full bg-brand" />
        </div>
      )}
    </div>
  );
};
