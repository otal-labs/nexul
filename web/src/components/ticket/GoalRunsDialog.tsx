import { useState } from "react";

import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useApproveGoal } from "@/hooks/GoalRunHooks";
import { MAX_GOAL_PARALLEL, type GoalApproval } from "@/models/GoalRuns";
import type { ListedPlay } from "@/models/Play";

interface GoalRunsDialogProps {
  goalId: string;
  approval: GoalApproval | null;
  plays: ListedPlay[];
  onClose: () => void;
}

// What a person approves for a split goal: the play, how many run at once, and their own yes to the pieces that are theirs.
export const GoalRunsDialog = ({ goalId, approval, plays, onClose }: GoalRunsDialogProps) => {
  const approve = useApproveGoal(goalId);
  const [playId, setPlayId] = useState(approval?.play_id ?? plays.find((p) => p.builtin_key === "fix-with-ai")?.id ?? plays[0]?.id ?? "");
  const [limit, setLimit] = useState(String(approval?.max_parallel ?? 2));
  const [mine, setMine] = useState(false);
  const atOnce = Number(limit);
  const valid = playId !== "" && Number.isInteger(atOnce) && atOnce >= 1 && atOnce <= MAX_GOAL_PARALLEL;

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <form
          className="grid gap-4"
          onSubmit={(e) => {
            e.preventDefault();
            approve.mutate({ play_id: playId, max_parallel: atOnce, mine }, { onSuccess: onClose });
          }}
        >
          <DialogHeader>
            <DialogTitle>Run the sub-tickets</DialogTitle>
            <DialogDescription>Each one starts when nothing blocks it, on the computer of whoever agrees to run it.</DialogDescription>
          </DialogHeader>
          <div className="grid gap-1.5">
            <label htmlFor="goal-play" className="text-sm font-medium">
              Play
            </label>
            <Select value={playId} onValueChange={setPlayId}>
              <SelectTrigger id="goal-play" className="w-full">
                <SelectValue placeholder="Pick a play" />
              </SelectTrigger>
              <SelectContent>
                {plays.map((p) => (
                  <SelectItem key={p.id} value={p.id}>
                    {p.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="grid gap-1.5">
            <label htmlFor="goal-limit" className="text-sm font-medium">
              Runs at once
            </label>
            <Input id="goal-limit" type="number" min={1} max={MAX_GOAL_PARALLEL} value={limit} onChange={(e) => setLimit(e.target.value)} className="w-24" />
          </div>
          <label htmlFor="goal-mine" className="flex items-start gap-2 text-sm">
            <Checkbox id="goal-mine" checked={mine} onCheckedChange={(on) => setMine(on === true)} className="mt-0.5" />
            Run mine and the unassigned ones on my computer
          </label>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" disabled={!valid || approve.isPending}>
              {approval ? "Save" : "Approve"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
};
