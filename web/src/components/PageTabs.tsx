import { useRef, type ReactNode } from "react";
import { useLocation, useNavigate } from "react-router";

import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { TabUnderline } from "@/components/ActiveIndicator";
import { UpdateDot } from "@/components/UpdateDot";
import { useSwapEntrance } from "@/hooks/useSwapEntrance";
import { useTabPath } from "@/hooks/useTabPath";
import { cn } from "@/lib/utils";

export interface PageTab {
  value: string;
  label: string;
  /** A hidden tab has no trigger and can't be selected, even by its path segment. */
  hidden?: boolean;
  /** Set to show the update dot beside the label, with this as its screen-reader hint. */
  dot?: string | undefined;
}

interface PageTabsProps {
  label: string;
  tabs: PageTab[];
  children: ReactNode;
  className?: string;
  /** Sits right-aligned on the tab row, and keeps the row when only one tab shows. */
  trailing?: ReactNode;
}

// The active tab is the path's last segment so it survives a reload and can be linked; the first visible tab has no segment, and a missing or unknown one falls back to it.
export const PageTabs = ({ label, tabs, children, className, trailing }: PageTabsProps) => {
  const navigate = useNavigate();
  const { search } = useLocation();
  const { current, tabPath } = useTabPath();
  const root = useRef<HTMLDivElement>(null);
  const visible = tabs.filter((tab) => !tab.hidden);
  const active = visible.find((tab) => tab.value === current) ?? visible[0];
  useSwapEntrance(
    active?.value ?? "",
    () => (active ? visible.indexOf(active) : 0),
    () => root.current?.querySelector(':scope > [role="tabpanel"][data-state="active"]'),
    () => "x",
  );
  if (!active) return null;

  const select = (value: string) =>
    navigate({ pathname: tabPath(value === visible[0]?.value ? undefined : value), search });

  return (
    <Tabs ref={root} value={active.value} onValueChange={select} className={cn("gap-6", className)}>
      {(visible.length > 1 || trailing) && (
        <div className="relative">
          <TabsList
            variant="line"
            aria-label={label}
            className={cn(
              "relative isolate w-full justify-start gap-6 overflow-x-auto overflow-y-hidden scrollbar-none border-b border-border p-0",
              trailing && "pr-32",
            )}
          >
            <TabUnderline />
            {visible.map((tab) => (
              <TabsTrigger
                key={tab.value}
                value={tab.value}
                className="flex-none border-x-0 px-0 after:hidden"
                onMouseDown={(event) => {
                  // Radix focuses the trigger from script on mousedown, which Chrome draws as keyboard focus.
                  if (event.button !== 0 || event.ctrlKey) return;
                  event.preventDefault();
                  if (tab.value !== active.value) select(tab.value);
                }}
              >
                <span className="relative">
                  {tab.label}
                  {tab.dot && <UpdateDot label={tab.dot} className="-top-0.5 -right-2 ring-0" />}
                </span>
              </TabsTrigger>
            ))}
          </TabsList>
          {trailing && <div className="absolute inset-y-0 right-0 flex items-center">{trailing}</div>}
        </div>
      )}
      {children}
    </Tabs>
  );
};

interface PageTabsContentProps {
  value: string;
  children: ReactNode;
  className?: string;
  /** Set for a tab whose content stays mounted behind the others: whether another tab is the one shown. */
  behind?: boolean;
}

export const PageTabsContent = ({ value, children, className, behind }: PageTabsContentProps) => (
  <TabsContent value={value} {...(behind !== undefined && { forceMount: true, hidden: behind })} className={cn("min-w-0 space-y-6", className)}>
    {children}
  </TabsContent>
);
