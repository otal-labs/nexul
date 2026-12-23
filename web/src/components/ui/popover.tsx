import { Popover as PopoverPrimitive } from "radix-ui";
import { useComposedRefs } from "radix-ui/internal";
import { createContext, use, useCallback, useEffect, useRef, useState } from "react";

import { useLatestCallback } from "@/hooks/useLatestCallback";
import { cn } from "@/lib/utils";

const TriggerGoneContext = createContext<() => void>(() => {});

function Popover({ open, defaultOpen = false, onOpenChange, ...props }: React.ComponentProps<typeof PopoverPrimitive.Root>) {
  const [own, setOwn] = useState(defaultOpen);
  const isOpen = open ?? own;
  const change = (next: boolean) => {
    setOwn(next);
    onOpenChange?.(next);
  };
  const triggerGone = useLatestCallback(() => {
    if (isOpen) change(false);
  });
  return (
    <TriggerGoneContext value={triggerGone}>
      <PopoverPrimitive.Root data-slot="popover" open={isOpen} onOpenChange={change} {...props} />
    </TriggerGoneContext>
  );
}

function PopoverTrigger({ ref, ...props }: React.ComponentProps<typeof PopoverPrimitive.Trigger>) {
  const triggerGone = use(TriggerGoneContext);
  const node = useRef<HTMLButtonElement | null>(null);
  const mounted = useRef(false);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  // A gated trigger turns to plain text when its person loses the right, and the popover, left with nothing to hang from, jumped to the window's corner.
  const watch = useCallback(
    (next: HTMLButtonElement | null) => {
      node.current = next;
      // Refs are taken off and put back within one commit, so only one still off after it is gone.
      if (!next) queueMicrotask(() => mounted.current && !node.current && triggerGone());
    },
    [triggerGone],
  );
  const composed = useComposedRefs(ref, watch);
  return <PopoverPrimitive.Trigger data-slot="popover-trigger" ref={composed} {...props} />;
}

function PopoverAnchor({ ...props }: React.ComponentProps<typeof PopoverPrimitive.Anchor>) {
  return <PopoverPrimitive.Anchor data-slot="popover-anchor" {...props} />;
}

function PopoverContent({
  className,
  align = "start",
  sideOffset = 4,
  ...props
}: React.ComponentProps<typeof PopoverPrimitive.Content>) {
  return (
    <PopoverPrimitive.Portal>
      <PopoverPrimitive.Content
        data-slot="popover-content"
        align={align}
        sideOffset={sideOffset}
        // An open dialog's scroll lock cancels wheel and touch scrolling outside its own box, which includes this portal.
        onWheel={(e) => e.stopPropagation()}
        onTouchMove={(e) => e.stopPropagation()}
        className={cn(
          "z-50 origin-(--radix-popover-content-transform-origin) w-72 float-surface glass-menu rounded-lg p-3 text-popover-foreground outline-hidden",
          className,
        )}
        {...props}
      />
    </PopoverPrimitive.Portal>
  );
}

export { Popover, PopoverTrigger, PopoverContent, PopoverAnchor };
