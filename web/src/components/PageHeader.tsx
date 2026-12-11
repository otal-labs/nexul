import { useState, type ReactNode } from "react";

import { PageBreadcrumb, type Crumb } from "@/components/PageBreadcrumb";
import { cn } from "@/lib/utils";
import { markClamped } from "@/utils/ClampUtility";

// The display face for a headline; never below 20px. Empty-state and showcase headlines add their own size.
export const displayTitleClass = "type-display text-balance break-words";

const titleSizeClass = (length: number) => {
  if (length > 100) return "text-xl";
  if (length > 50) return "text-2xl";
  return "text-title";
};

// A title someone typed steps down the scale as it grows (28, 24, 20px), so a sentence-long one stays a header.
export const pageTitleClassFor = (title: string) => `${displayTitleClass} ${titleSizeClass(title.length)}`;

interface ClampedTitleProps {
  title: string;
  children: ReactNode;
}

// A page title holds three lines; past them its last line fades and a button opens the rest. Editing opens it too.
export const ClampedTitle = ({ title, children }: ClampedTitleProps) => {
  const [open, setOpen] = useState(false);
  return (
    <>
      <div
        ref={markClamped}
        className={cn(
          pageTitleClassFor(title),
          "peer overflow-hidden focus-within:max-h-none data-clamped:not-focus-within:title-clamp-fade",
          !open && "max-h-[3lh]",
        )}
      >
        <div>{children}</div>
      </div>
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
        className={cn(
          "mt-1 hidden text-xs text-muted-foreground transition-colors duration-150 ease-standard peer-data-clamped:inline-flex hover:text-foreground focus-visible:text-foreground",
          open && "inline-flex",
        )}
      >
        {open ? "Show less" : "Show full title"}
      </button>
    </>
  );
};

// A rail beside a record whose crumbs stay pinned: it sticks just under them.
export const stickyRailClass = "sticky top-[4.5rem] max-h-[calc(100vh-6rem)]";

interface PageHeaderProps {
  title: ReactNode;
  crumbs?: Crumb[];
  meta?: ReactNode;
  actions?: ReactNode;
  // Held right after the breadcrumb when actionsOn is "crumbs", so it never moves with the actions.
  afterCrumbs?: ReactNode;
  // "crumbs" puts the actions on the breadcrumb's line, so the title keeps the pane's full width (the doc pane).
  actionsOn?: "title" | "crumbs";
  // A mark before the title and its meta line, centred on the pair: the board's project mark.
  leading?: ReactNode;
  // Adjusts the actions block itself, such as aligning it with the title block.
  actionsClassName?: string;
  className?: string;
}

export const PageHeader = ({ title, crumbs, meta, actions, afterCrumbs, actionsOn = "title", leading, actionsClassName, className }: PageHeaderProps) => (
  <>
  {actionsOn === "crumbs" && (
    // Outside the header so it stays pinned for the whole record; its 24px lead sits under the scroller's top fade.
    <div className="sticky-crumbs -mt-6 flex min-h-7 flex-wrap items-center gap-x-4 gap-y-2 pt-6 pb-2">
      {crumbs && crumbs.length > 0 && <PageBreadcrumb crumbs={crumbs} className="min-w-0" />}
      {afterCrumbs && <div className="flex shrink-0 items-center">{afterCrumbs}</div>}
      {actions && <div className="ml-auto flex min-w-0 flex-wrap items-center justify-end gap-2">{actions}</div>}
    </div>
  )}
  <header className={cn("border-b border-border pb-5", className)}>
    {actionsOn === "title" && crumbs && crumbs.length > 0 && <PageBreadcrumb crumbs={crumbs} className="mb-2" />}
    <div className="flex flex-wrap items-start justify-between gap-x-4 gap-y-3">
      <div className="flex min-w-0 flex-1 basis-80 items-center gap-3.5">
        {leading}
        <div className="min-w-0 flex-1">
          {typeof title === "string" && (
            <ClampedTitle title={title}>
              <h1 dir="auto" className={pageTitleClassFor(title)}>
                {title}
              </h1>
            </ClampedTitle>
          )}
          {typeof title !== "string" && title}
          {/* One line held for the facts, so those that arrive after the page never push it down. */}
          {meta && (
            <div className="mt-2 flex min-h-5 flex-wrap items-center gap-x-3 gap-y-1 text-sm text-muted-foreground">
              {meta}
            </div>
          )}
        </div>
      </div>
      {actionsOn === "title" && actions && <div className={cn("flex shrink-0 flex-wrap items-center gap-2", actionsClassName)}>{actions}</div>}
    </div>
  </header>
  </>
);
