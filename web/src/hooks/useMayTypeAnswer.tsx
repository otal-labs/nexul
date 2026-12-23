import { useFetchMe } from "@/hooks/AuthHooks";
import { useLiveTeammatesSteer } from "@/hooks/TrailHooks";
import type { Trail } from "@/models/Trail";

// Mirrors the server's rule: a teammate's own words reach a run only while its starter lets teammates steer it.
export const useMayTypeAnswer = (trail: Trail | undefined): boolean => {
  const { data: me } = useFetchMe();
  const teammates = useLiveTeammatesSteer(trail);
  return teammates || (trail !== undefined && me?.user?.id === trail.starter_id);
};
