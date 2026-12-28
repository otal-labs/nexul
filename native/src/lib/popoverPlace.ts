// Opens a popover under the point it is about, or over it from the lower half of the window, so it never runs off the bottom edge.
export const popoverPlace = (above: number, below: number, windowHeight: number): { top: number } | { bottom: number } =>
  below > windowHeight / 2 ? { bottom: windowHeight - above } : { top: below };
