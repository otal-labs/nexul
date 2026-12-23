// A control, or for one in an open menu, list or popover the trigger behind it: that is where focus goes once it closes.
export const homeOf = (from: EventTarget | null): HTMLElement | null => {
  if (!(from instanceof HTMLElement) || from === document.body) return null;
  const floating = from.closest("[data-radix-popper-content-wrapper]")?.querySelector("[id]");
  if (!floating) return from;
  return homeOf(document.querySelector(`[aria-controls="${CSS.escape(floating.id)}"]`));
};

let observer: MutationObserver | undefined;

const focusOnceLive: MutationCallback = (records) => {
  const target = records[0]?.target;
  if (target instanceof HTMLElement && !target.matches(":disabled") && document.activeElement === document.body) target.focus();
};

const watch = (control: HTMLElement) => {
  observer?.disconnect();
  // Made on first use, since code without a page imports this through the dialog.
  observer ??= new MutationObserver(focusOnceLive);
  observer.observe(control, { attributeFilter: ["disabled"] });
};

// Focuses a control, once it is live when a request it started has it disabled: a closing dialog hands focus back to one
// that often just went busy.
export const focusWhenLive = (control: HTMLElement): void => {
  control.focus();
  if (control.matches(":disabled")) watch(control);
};

// A control is disabled while its request runs, and the browser drops the focus of one that is, so a keyboard would
// start over at the top of the page. This hands focus back once the control is live, unless the person went elsewhere.
export const keepFocusWhileBusy = (): void => {
  document.addEventListener("pointerdown", () => observer?.disconnect(), true);
  document.addEventListener("focusin", (event) => {
    const home = homeOf(event.target);
    if (home) watch(home);
  });
};
