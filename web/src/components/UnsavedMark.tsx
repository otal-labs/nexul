// A tab's unsaved dot again on the row that holds the change, so a long tab shows where it is.
export const UnsavedMark = () => (
  <>
    <span aria-hidden className="size-1.5 shrink-0 rounded-full bg-foreground" />
    <span className="sr-only">, unsaved</span>
  </>
);
