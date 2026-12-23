import { useId } from "react";
import { ZapIcon } from "lucide-react";

import { subjectOf } from "@nexul/client-core/autoPlayText";

import { ActionButton } from "@/components/action/ActionButton";
import { ActionSwitch } from "@/components/action/ActionSwitch";
import { ComputerPills, pillClass } from "@/components/agent/ComputerPills";
import { RowChevron } from "@/components/agent/RowChevron";
import { stopRowClick, treeRowClass } from "@/components/agent/treeRow";
import { AutoPlayEditor } from "@/components/autoplay/AutoPlayEditor";
import { AutoPlaySentence } from "@/components/autoplay/AutoPlaySentence";
import { inlineActionClass } from "@/components/autoplay/ComposerControls";
import { CurrentRowEdge, currentRowFillClass } from "@/components/CurrentRow";
import { useAutoPlayPlaces } from "@/hooks/useAutoPlayPlaces";
import { useOpenRow } from "@/hooks/useOpenRow";
import { useUpdateAutoPlay } from "@/hooks/PlayHooks";
import { cn } from "@/lib/utils";
import { newAutoPlayRow } from "@/models/Agent";
import { toRequest, type AutoPlay } from "@/models/AutoPlay";
import type { Play } from "@/models/Play";

interface AutoPlayTreeRowProps {
  play: Play;
  autoPlay: AutoPlay;
  open: boolean;
}

// An auto play under its play: "⚡ When it …", the computers it would run on, and its own switch; the whole row opens its editor.
const AutoPlayTreeRow = ({ play, autoPlay, open }: AutoPlayTreeRowProps) => {
  const { toggle } = useOpenRow();
  const update = useUpdateAutoPlay(autoPlay.workspace_id, autoPlay.play_id);
  const places = useAutoPlayPlaces(autoPlay, autoPlay.computer_rule);
  const id = useId();
  const unset = places?.kind === "role" && places.role === "nobody";

  return (
    <div data-off={!autoPlay.enabled || undefined} onClick={() => toggle(autoPlay.id)} className={cn(treeRowClass, "min-h-10 py-1.5 pl-12", open && currentRowFillClass)}>
      <span aria-hidden className="absolute top-0 left-7 h-1/2 w-3.5 rounded-bl-md border-b border-l border-border" />
      {open && <CurrentRowEdge />}
      <button type="button" aria-expanded={open} className="inset-focus min-w-0 rounded-md py-0.5 text-left sm:col-span-2 lg:col-span-3">
        <span className="flex items-start gap-1.5">
          <RowChevron open={open} className="mt-0.5" />
          <span className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1.5">
            <span id={id} className={cn("min-w-0 text-row [overflow-wrap:anywhere]", autoPlay.enabled ? "text-foreground" : "text-muted-foreground")}>
              <ZapIcon aria-hidden className="mr-1.5 mb-0.5 inline size-3.5" />
              <AutoPlaySentence autoPlay={autoPlay} subject={subjectOf(play.type)} />
            </span>{" "}
            {(places || autoPlay.one_at_a_time) && (
              <span className="flex flex-wrap items-center gap-1">
                {places && <ComputerPills places={places} />}
                {autoPlay.one_at_a_time && <span className={cn(pillClass, "text-muted-foreground")}>One at a time</span>}
              </span>
            )}
          </span>
        </span>
      </button>
      <span onClick={stopRowClick} className="flex justify-end">
        <span id={`${id}-turn`} hidden>
          Turn
        </span>
        <span id={`${id}-off`} hidden>
          on or off
        </span>
        <ActionSwitch
          permission="autoplays:write"
          verb="switch auto plays on or off"
          checked={autoPlay.enabled}
          onCheckedChange={(enabled) => update.mutate({ id: autoPlay.id, input: { ...toRequest(autoPlay), enabled } })}
          disabled={unset}
          {...(unset && { title: "Set who it runs as first" })}
          aria-label="Turn this auto play on or off"
          labelledBy={`${id}-turn ${id} ${id}-off`}
        />
      </span>
    </div>
  );
};

// An auto play's row, with its editor under it while it is the open row.
export const AutoPlayBranch = ({ play, autoPlay, open }: AutoPlayTreeRowProps) => {
  const { setOpen } = useOpenRow();
  return (
    <div>
      <AutoPlayTreeRow play={play} autoPlay={autoPlay} open={open} />
      {open && <AutoPlayEditor key={autoPlay.id} play={play} autoPlay={autoPlay} onClose={() => setOpen("")} />}
    </div>
  );
};

// "+ Add auto play", the compact, muted last row of a play's branch, and under it a new auto play's editor while it is the open row.
// Drawn while the play is open or has no auto plays (shown); otherwise folded to no height rather than display none, so Tab
// from the play still reaches it and the focus reveals it.
export const NewAutoPlayBranch = ({ play, shown }: { play: Play; shown: boolean }) => {
  const { open, setOpen, toggle } = useOpenRow();
  const key = newAutoPlayRow(play.id);
  const unfolded = open === key;
  return (
    <div>
      <div
        className={cn(
          "relative flex items-center overflow-hidden pl-[4.375rem]",
          shown || unfolded ? "h-7" : "h-0 group-focus-within/play:h-7 group-hover/play:h-7",
          unfolded && currentRowFillClass,
        )}
      >
        {unfolded && <CurrentRowEdge />}
        <ActionButton
          permission="autoplays:write"
          verb="add auto plays"
          type="button"
          variant="ghost"
          size="sm"
          aria-expanded={unfolded}
          aria-label="+ Add auto play"
          className={cn(inlineActionClass, "h-7 gap-0 px-0 font-normal hover:bg-transparent")}
          onClick={() => toggle(key)}
        >
          <span aria-hidden className="inline-block w-5">
            +
          </span>
          Add auto play
        </ActionButton>
      </div>
      {unfolded && <AutoPlayEditor play={play} autoPlay={null} onClose={() => setOpen("")} />}
    </div>
  );
};
