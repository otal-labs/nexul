import { answeredWait, type TrailState } from "@nexul/client-core/trail";

import { Orbit } from "@/components/Orbit";
import { StatusDone, CircleMinus, CircleQuestionMark, StatusCancelled } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import type { TrailQuestion } from "@/models/Trail";

interface RunMarkProps {
  state: TrailState;
  question?: TrailQuestion | null | undefined;
}

// How a run stands: turning while it works, the ember question while it asks, still while an answered one waits its turn, then how it ended.
export const RunMark = ({ state, question }: RunMarkProps) => {
  if (state === "done") return <Icon as={StatusDone} className="size-5 text-success" />;
  if (state === "failed") return <Icon as={StatusCancelled} className="size-5 text-destructive" />;
  if (state === "interrupted") return <Icon as={CircleMinus} className="size-5 text-destructive" />;
  if (state === "waiting" && !answeredWait(state, question)) return <Icon as={CircleQuestionMark} className="size-5 text-brand" />;
  return <Orbit size={20} live={state !== "waiting"} />;
};
