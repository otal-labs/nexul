import { useSyncExternalStore } from "react";

const subscribe = (onChange: () => void) => {
  document.addEventListener("selectionchange", onChange);
  return () => document.removeEventListener("selectionchange", onChange);
};

// The text selected inside the doc body, empty otherwise; read on every change so a tap on Comment still sees it on touch.
const snapshot = () => {
  const selection = document.getSelection();
  const inBody = selection?.anchorNode?.parentElement?.closest("[data-doc-body]");
  return inBody ? (selection?.toString().trim() ?? "") : "";
};

export const useDocSelection = () => useSyncExternalStore(subscribe, snapshot, () => "");
