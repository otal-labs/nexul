import { useRouter } from "expo-router";
import { useCallback } from "react";

import { trailQuery } from "@/hooks/TrailHooks";
import { useReadAhead } from "@/lib/readAhead";
import { runRoute, type RunTab } from "@/models/Play";
import type { Trail } from "@/models/Trail";

// Opens a run from a row, its read already out. From a sheet the sheet closes first and the run lands over its tab's own list.
export const useOpenRun = (tab: RunTab, fromSheet = false) => {
  const router = useRouter();
  const readAhead = useReadAhead();
  return useCallback(
    (run: Pick<Trail, "id">) => {
      readAhead(trailQuery.options(run.id));
      if (!fromSheet) return router.push(runRoute(tab, run.id));
      router.back();
      router.push(runRoute(tab, run.id), { withAnchor: true });
    },
    [router, readAhead, tab, fromSheet],
  );
};
