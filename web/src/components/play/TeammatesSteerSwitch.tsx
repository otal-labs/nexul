import { Switch } from "@/components/ui/switch";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useLiveTeammatesSteer, useSetTeammatesSteer } from "@/hooks/TrailHooks";
import { useCanActOnTrail } from "@/hooks/useCanActOnTrail";
import { cn } from "@/lib/utils";
import type { Trail } from "@/models/Trail";

interface TeammatesSteerSwitchProps {
  trail: Trail;
  className?: string;
}

// Lets teammates steer a run and type an answer to its question: the starter's to turn on, a plays:write holder's to turn off.
export const TeammatesSteerSwitch = ({ trail, className }: TeammatesSteerSwitchProps) => {
  const { data: me } = useFetchMe();
  const canAct = useCanActOnTrail(trail);
  const teammates = useLiveTeammatesSteer(trail);
  const setTeammates = useSetTeammatesSteer();
  if (me?.user?.id !== trail.starter_id && !(canAct && teammates)) return null;
  return (
    <label className={cn("flex items-center gap-2 text-sm", className)}>
      <Switch checked={teammates} disabled={setTeammates.isPending} onCheckedChange={(on) => setTeammates.mutate({ trailId: trail.id, on })} />
      Teammates can steer
    </label>
  );
};
