import { useCallback, useEffect, useRef } from "react";
import { useBlocker, useLocation, type Location } from "react-router";

import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import { useLatestCallback } from "@/hooks/useLatestCallback";
import { OPEN_PARAM } from "@/models/Agent";

// Leaving held changes asks first; `stays` says which addresses still show them (a page's own tabs). A reload asks in
// the browser's own words. dirty may be asked at the moment of leaving. It hands back a release: called before a close that was saved or already confirmed.
export const useLeaveGuard = (
  dirty: boolean | (() => boolean),
  stays: (next: Location) => boolean,
  onDiscard: () => void,
  message = "Your ticks on this page haven't been saved.",
) => {
  const released = useRef(false);
  const isDirty = useLatestCallback(() => (typeof dirty === "function" ? dirty() : dirty));
  const watches = dirty !== false;
  const blocker = useBlocker(({ nextLocation }) => isDirty() && !released.current && !stays(nextLocation));
  const { open } = useConfirmationDialog();
  const discard = useLatestCallback(onDiscard);
  useEffect(() => {
    if (blocker.state !== "blocked") return;
    void open({ title: "Discard changes?", message, confirmLabel: "Discard changes" }).then((ok) => {
      if (!ok) {
        blocker.reset();
        return;
      }
      discard();
      blocker.proceed();
    });
  }, [blocker, open, discard, message]);
  useEffect(() => {
    if (!watches) return;
    const ask = (event: BeforeUnloadEvent) => {
      if (isDirty() && !released.current) event.preventDefault();
    };
    window.addEventListener("beforeunload", ask);
    return () => window.removeEventListener("beforeunload", ask);
  }, [watches, isDirty]);
  return useCallback(() => {
    released.current = true;
  }, []);
};

// The same for an editor unfolded under its row (`?open=`): another row, tab or page takes it away. Returns its close.
export const useRowLeaveGuard = (dirty: boolean, row: string, message: string, onClose: () => void) => {
  const { pathname } = useLocation();
  const stays = (next: Location) => next.pathname === pathname && new URLSearchParams(next.search).get(OPEN_PARAM) === row;
  const release = useLeaveGuard(dirty, stays, () => undefined, message);
  return useLatestCallback(() => {
    release();
    onClose();
  });
};
