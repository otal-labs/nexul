import { ChevronDown, LoaderCircle, Sparkles, Square } from "lucide-react";
import { useState } from "react";

import { Button } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { ReadinessFixLink } from "@/components/pairing/ReadinessFixLink";
import { PlayRunDialog } from "@/components/play/PlayRunDialog";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useFetchApplicablePlays } from "@/hooks/PlayHooks";
import { useActiveTrail, useStopTrail } from "@/hooks/TrailHooks";
import { useHasPermission } from "@/hooks/WorkspaceHooks";
import { useRunBlock } from "@/hooks/PairingProjectHooks";
import { RELEASE_NOTES_KEY, RETROSPECTIVE_KEY, type Play } from "@/models/Play";

interface PlayMenuRowProps {
  play: Play;
  disabled: boolean;
  onChoose: (play: Play) => void;
}

// One row in the Plays menu: label and description, disabled together with the reason shown above the list.
const PlayMenuRow = ({ play, disabled, onChoose }: PlayMenuRowProps) => (
  <button
    type="button"
    disabled={disabled}
    onClick={() => onChoose(play)}
    className="flex w-full flex-col items-start rounded-md px-2 py-1.5 text-left transition-colors duration-150 ease-standard hover:bg-accent disabled:opacity-50"
  >
    <span className="text-sm font-medium">{play.label}</span>
    {play.description !== "" && <span className="font-mono text-xs text-muted-foreground">{play.description}</span>}
  </button>
);

const disabledReason = (running: boolean, blocked: string | undefined): string => {
  if (running) return "a run is in progress";
  return blocked ?? "";
};

interface PlaysMenuProps {
  workspaceId: string;
  projectId: string;
  docId: string;
}

// Hidden without docs:thread or with no doc play the viewer can run; the starter or a
// plays:write holder gets a Stop row for the active trail instead of the disabled play list.
export const PlaysMenu = ({ workspaceId, projectId, docId }: PlaysMenuProps) => {
  const canThread = useHasPermission("docs:thread");
  const canWrite = useHasPermission("plays:write");
  const { data: me } = useFetchMe();
  const { data: applicable } = useFetchApplicablePlays(workspaceId, projectId, "doc", undefined);
  // A release's notes and a retrospective are drafted from their own pages: here every doc would offer them.
  const plays = applicable?.filter((p) => p.can_run && p.builtin_key !== RELEASE_NOTES_KEY && p.builtin_key !== RETROSPECTIVE_KEY);
  const block = useRunBlock(projectId);
  const blocked = block?.message;
  const activeTrail = useActiveTrail("doc", docId);
  const stopTrail = useStopTrail();
  const [menuOpen, setMenuOpen] = useState(false);
  const [chosenPlay, setChosenPlay] = useState<Play | null>(null);

  if (!canThread) return null;
  if (!plays || plays.length === 0) return null;

  const running = activeTrail !== undefined;
  const canStop = running && (activeTrail.starter_id === me?.user.id || canWrite);
  const reason = disabledReason(running, blocked);
  const rowsDisabled = reason !== "" || blocked === undefined;

  const choose = (play: Play) => {
    setMenuOpen(false);
    setChosenPlay(play);
  };

  return (
    <>
      <Popover open={menuOpen} onOpenChange={setMenuOpen}>
        <PopoverTrigger asChild>
          <Button variant="outline" size="sm" className="h-7 text-xs">
            <Sparkles className="size-3.5" aria-hidden />
            Plays
            <ChevronDown className="size-3.5 text-muted-foreground" aria-hidden />
          </Button>
        </PopoverTrigger>
        <PopoverContent align="end" className="w-72 p-1">
          {reason !== "" && (
            <p className="px-2 py-1.5 font-mono text-xs text-muted-foreground">
              {reason} {!running && block?.link && <ReadinessFixLink {...block.link} />}
            </p>
          )}
          {canStop && (
            <Button
              variant="outline"
              size="sm"
              className="mb-1 w-full border-warning/50"
              disabled={stopTrail.isPending}
              onClick={() => stopTrail.mutate(activeTrail.id)}
            >
              <LoaderCircle className="size-3.5 animate-spin motion-reduce:animate-none text-warning" aria-hidden />
              Stop {activeTrail.play_label}
              <Square className="ml-1 size-3 fill-current" aria-hidden />
            </Button>
          )}
          {plays.map((play) => (
            <PlayMenuRow key={play.id} play={play} disabled={rowsDisabled} onChoose={choose} />
          ))}
        </PopoverContent>
      </Popover>
      {chosenPlay && (
        <PlayRunDialog
          play={chosenPlay}
          projectId={projectId}
          targetType="doc"
          targetId={docId}
          open={chosenPlay !== null}
          onClose={() => setChosenPlay(null)}
        />
      )}
    </>
  );
};
