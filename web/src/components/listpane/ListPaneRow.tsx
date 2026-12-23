import type { DraggableSyntheticListeners } from "@dnd-kit/core";
import { useCallback, useEffect, useRef, type CSSProperties, type ReactNode } from "react";
import { Link } from "react-router";

import { currentRowFillClass, CurrentRowEdge } from "@/components/CurrentRow";
import type { RowMenu } from "@/components/listpane/rowMenu";
import { RowContextMenu } from "@/components/listpane/RowContextMenu";
import type { useHoverPrefetch } from "@/hooks/useHoverPrefetch";
import { cn } from "@/lib/utils";

interface ListPaneRowProps {
  to: string;
  title: string;
  /** Mutes the title, for a record that is switched off. */
  muted?: boolean;
  /** A small kind icon before the title, such as a doc's page. */
  leading?: ReactNode;
  /** A small state icon after the title, such as a lock. */
  titleIcon?: ReactNode;
  /** Sets the title in another face, such as the mono of a computer's hostname. */
  titleClassName?: string;
  snippet?: string;
  /** A second line with marks in it, in place of the plain snippet. */
  detail?: ReactNode;
  selected: boolean;
  /** Time, avatar, chips: the action cluster takes their place on hover, focus, and selection. */
  meta?: ReactNode;
  actions?: ReactNode;
  /** The row's right-click menu. */
  menu?: RowMenu | undefined;
  /** Always visible at the right edge, e.g. a switch. */
  trailing?: ReactNode;
  /** One truncated line at a 32px pitch instead of up to two wrapped lines. */
  dense?: boolean;
  /** One line of title with its full text in the tooltip, for a list whose rows keep one height (roles). */
  oneLineTitle?: boolean;
  /** Sets meta and trailing on the title's first line instead of centring them on a row whose title may wrap. */
  metaOnTitleLine?: boolean;
  /** Loads what the row opens once the pointer rests on it or it takes focus. */
  prefetch?: ReturnType<typeof useHoverPrefetch>;
  /** Lets the row be picked up, by a mouse or a held touch, from anywhere on it. */
  drag?: { setNodeRef: (el: HTMLElement | null) => void; listeners: DraggableSyntheticListeners; isDragging: boolean; style?: CSSProperties };
}

// The link's ::after covers the row so the whole row opens it; actions and trailing sit above that layer.
export const ListPaneRow = ({ to, title, muted = false, leading, titleIcon, titleClassName, snippet = "", detail, selected, meta, actions, menu, trailing, dense = false, oneLineTitle = false, metaOnTitleLine = false, prefetch, drag }: ListPaneRowProps) => {
  // Inline in the title's line box, a mono count sits on the title's baseline instead of centring in it.
  const onTitleLine = metaOnTitleLine && cn("block h-lh text-row", dense ? "mt-1.5 pointer-coarse:mt-3" : "mt-2");
  const titleLineBox = metaOnTitleLine && cn("h-lh text-row", dense ? "mt-1.5 pointer-coarse:mt-3" : "mt-2");
  const ref = useRef<HTMLLIElement>(null);
  const setDragNode = drag?.setNodeRef;
  const setRef = useCallback(
    (el: HTMLLIElement | null) => {
      ref.current = el;
      setDragNode?.(el);
    },
    [setDragNode],
  );
  const hasActions = !!actions;
  // A detail line under a title-line time takes the row's full width: the time sits in the title line's corner instead of a column.
  const cornerMeta = metaOnTitleLine && !!detail && !!meta && !hasActions && !trailing;

  // A deep link can select a row far down the list; when that scrolls it, the top edge then lands between rows, never mid-row.
  useEffect(() => {
    const row = ref.current;
    if (!selected || !row) return;
    const scroller = row.closest<HTMLElement>(".scroll-edge");
    const before = scroller?.scrollTop;
    row.scrollIntoView?.({ block: "nearest" });
    if (!scroller || scroller.scrollTop === before) return;
    const edge = scroller.getBoundingClientRect().top;
    const cut = [...scroller.querySelectorAll("li")].find((li) => li.getBoundingClientRect().top < edge && li.getBoundingClientRect().bottom > edge);
    if (cut) scroller.scrollTop += cut.getBoundingClientRect().bottom - edge;
  }, [selected]);

  return (
    <RowContextMenu menu={menu}>
      <li
        ref={setRef}
        {...prefetch}
        {...drag?.listeners}
        style={drag?.style}
        className={cn(
          "group relative my-0.5 flex scroll-my-10 gap-2 rounded-md px-3 transition-colors duration-150 ease-standard",
          metaOnTitleLine ? "items-start" : "items-center",
          snippet === "" && !detail && (dense ? "min-h-8" : "min-h-10 pointer-coarse:min-h-11"),
          (snippet !== "" || !!detail) && "min-h-14",
          selected ? currentRowFillClass : "hover:bg-accent",
          drag?.isDragging && "opacity-50",
        )}
      >
        {selected && <CurrentRowEdge className="z-10 group-has-[:focus-visible]:left-1" />}
        <Link
          to={to}
          aria-current={selected ? "page" : undefined}
          draggable={drag ? false : undefined}
          className={cn("quiet-focus min-w-0 flex-1 after:absolute after:inset-0 after:rounded-md focus-visible:after:outline-2 focus-visible:after:-outline-offset-2 focus-visible:after:outline-focus", dense ? "py-1.5 pointer-coarse:py-3" : "py-2")}
        >
          <span className={cn("flex min-w-0 items-start gap-1.5 text-row", cornerMeta && "pr-12")}>
            {leading && <span className="flex h-lh shrink-0 items-center">{leading}</span>}
            <span dir="auto" title={title} className={cn("min-w-0 text-foreground", titleClassName, muted && "text-muted-foreground", dense || oneLineTitle ? "truncate" : "line-clamp-2 break-words text-balance", selected && "font-medium")}>
              {title}
            </span>
            {titleIcon && <span className="flex h-lh shrink-0 items-center">{titleIcon}</span>}
          </span>
          {snippet !== "" && (
            <span dir="auto" className="block truncate text-xs text-muted-foreground">
              {snippet}
            </span>
          )}
          {!!detail && <span className="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground">{detail}</span>}
        </Link>
        {!!meta && (
          <div
            className={cn(
              "flex shrink-0 items-center gap-1.5",
              onTitleLine,
              cornerMeta && "absolute top-0 right-3",
              hasActions && "group-focus-within:hidden group-hover:hidden group-has-[[data-state=open]]:hidden",
              hasActions && selected && "hidden",
            )}
          >
            {meta}
          </div>
        )}
        {hasActions && (
          <div
            className={cn(
              "relative z-10 shrink-0 items-center gap-0.5 group-focus-within:flex group-hover:flex has-[[data-state=open]]:flex",
              selected ? "flex" : "hidden",
            )}
          >
            {actions}
          </div>
        )}
        {!!trailing && <div className={cn("relative z-10 flex shrink-0 items-center", titleLineBox)}>{trailing}</div>}
      </li>
    </RowContextMenu>
  );
};
