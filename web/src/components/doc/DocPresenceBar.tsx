import { PresenceSection } from "@/components/doc/collab/PresenceSection";
import type { CollabSession } from "@/components/doc/collab/useCollabSession";
import { formatUpdatedAgo } from "@/components/doc/docTime";
import { cn } from "@/lib/utils";

interface DocPresenceBarProps {
  session: Pick<CollabSession, "participants" | "connected" | "synced"> | null;
  updatedAt: string;
  size?: "sm" | "md";
}

// Until somebody has loaded the text into the live room it can be read but not typed in, which can take a while beside a tab
// that sleeps.
const stateOf = ({ connected, synced }: Pick<CollabSession, "connected" | "synced">) => {
  if (!connected) return "offline";
  return synced ? "live" : "loading text";
};

export const DocPresenceBar = ({ session, updatedAt, size }: DocPresenceBarProps) => (
  <div className="flex items-center gap-3">
    <PresenceSection participants={session?.participants ?? []} max={3} {...(size ? { size } : {})} />
    {session && (
      <span className="flex items-center gap-1.5 font-mono text-xs text-muted-foreground">
        <span
          className={cn(
            "size-1.5 rounded-full",
            stateOf(session) === "live" ? "animate-[status-pulse_2.4s_ease-standard_infinite] bg-success motion-reduce:animate-none" : "bg-muted-foreground/40",
          )}
          aria-hidden="true"
        />
        {stateOf(session)}
      </span>
    )}
    <span className="font-mono text-xs text-muted-foreground tabular-nums">updated {formatUpdatedAgo(updatedAt)}</span>
  </div>
);
