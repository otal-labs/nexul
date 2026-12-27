import { useRef, useState } from "react";

import { useHistoryCompare } from "@/hooks/HistoryCompareHooks";
import { useFetchHistory } from "@/hooks/HistoryHooks";
import { useChangeStepper } from "@/hooks/HistoryStepperHooks";
import type { HistoryBodyKind, HistoryView } from "@/models/History";

interface HistoryPickerOptions {
  historyUrl: string;
  versionUrl: (version: number) => string;
  bodyKind: HistoryBodyKind;
  /** The version it opens on, instead of the one waiting to be merged, else the current one. */
  initialVersion?: number | undefined;
}

// An item's versions, the picked one, and that one compared with the version it follows: a pending version replaces the current one, any other the one before it.
export const useHistoryPicker = ({ historyUrl, versionUrl, bodyKind, initialVersion }: HistoryPickerOptions) => {
  const { data: history, error, isPending } = useFetchHistory(historyUrl);
  const [picked, pick] = useState(initialVersion);
  const [view, setView] = useState<HistoryView>("changes");
  const scroller = useRef<HTMLDivElement>(null);

  const versions = history?.versions;
  const live = versions?.find((v) => v.current);
  const current = versions?.find((v) => v.version === picked) ?? versions?.find((v) => v.status === "pending") ?? live ?? versions?.[0];
  const previous = current?.status === "pending" ? live : current && versions?.[versions.indexOf(current) + 1];

  const compare = useHistoryCompare(versionUrl, current?.version, previous?.version, view === "changes", bodyKind);
  const stepper = useChangeStepper(scroller, compare);

  return { history, versions, error, isPending, current, previous, pick, view, setView, compare, stepper, scroller, bodyKind };
};

export type HistoryPicker = ReturnType<typeof useHistoryPicker>;
