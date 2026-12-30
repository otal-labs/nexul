import { useRouter } from "expo-router";
import { Pressable } from "react-native";

import { BAR_HEIGHT, useBarStore } from "@/components/bar/barSpace";
import { Orbit } from "@/components/Orbit";
import { FLOAT } from "@/components/ui/capsule";
import { Text } from "@/components/ui/text";
import { useBarPlays } from "@/hooks/PlayHooks";
import { useNowCounts } from "@/hooks/TrailHooks";
import { cn } from "@/lib/utils";

const label = (running: number, waiting: number) =>
  ["Now", running > 0 && `${running} running`, waiting > 0 && `${waiting} waiting for an answer`].filter(Boolean).join(", ");

// The mark beside the bar: still when nothing runs, turning while a play does, with the count of those that need an answer.
export const NowOrb = () => {
  const router = useRouter();
  const shown = useBarStore((s) => s.hiders === 0);
  const { data: plays } = useBarPlays(shown);
  const { running, waiting } = useNowCounts(plays ?? []);
  return (
    <Pressable
      role="button"
      aria-label={label(running, waiting)}
      onPress={() => router.push("/now")}
      style={{ width: BAR_HEIGHT, height: BAR_HEIGHT }}
      className={cn("items-center justify-center rounded-full active:bg-float-selected", FLOAT)}
    >
      <Orbit size={28} live={shown && running + waiting > 0} plain={waiting > 0 || running === 0} />
      {waiting > 0 && (
        <Text maxFontSizeMultiplier={1} className="absolute right-0 top-0 h-4 min-w-4 overflow-hidden rounded-full bg-brand px-1 text-center text-initial font-semibold leading-4 text-brand-foreground">
          {waiting > 9 ? "9+" : waiting}
        </Text>
      )}
    </Pressable>
  );
};
