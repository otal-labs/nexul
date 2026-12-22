// A control is disabled while its request runs, and the browser drops the focus of one that is, so a keyboard would
// start over at the top of the page. This hands focus back once the control is live, unless the person went elsewhere.
export const keepFocusWhileBusy = (): void => {
  const observer = new MutationObserver((records) => {
    const target = records[0]?.target;
    if (target instanceof HTMLElement && !target.matches(":disabled") && document.activeElement === document.body) target.focus();
  });
  document.addEventListener("pointerdown", () => observer.disconnect(), true);
  document.addEventListener("focusin", (event) => {
    observer.disconnect();
    if (event.target instanceof HTMLElement) observer.observe(event.target, { attributeFilter: ["disabled"] });
  });
};
