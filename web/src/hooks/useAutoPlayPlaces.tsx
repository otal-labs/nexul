import { autoPlayPlaces, liveRule, type AutoPlayPlaces, type AutoPlayWhose } from "@nexul/client-core/autoPlayComputers";
import type { AutoPlayComputerRule } from "@nexul/client-core/autoPlayText";

import { useFetchMe } from "@/hooks/AuthHooks";
import { useListRunnableComputers } from "@/hooks/PairingHooks";
import type { Computer } from "@/models/Pairing";

// Where an auto play would run now, from the viewer's own computers; undefined until the viewer and their computers are read.
export const useAutoPlayPlaces = (autoPlay: AutoPlayWhose, rule: AutoPlayComputerRule | undefined): AutoPlayPlaces<Computer> | undefined => {
  const { data: me } = useFetchMe();
  const { data: computers } = useListRunnableComputers();
  if (!me || !computers) return undefined;
  const own = computers.filter((c) => !c.shared && !c.unfinished);
  return autoPlayPlaces(autoPlay, liveRule(rule, computers.map((c) => c.id)), me.user.id, own);
};
