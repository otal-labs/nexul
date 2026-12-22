// Loads the app afresh at a path, replacing the page in the tab's history, so nothing held in memory is left.
// Set first and then reloaded: going to an address that differs only after the # loads nothing.
export const startOver = (path: string) => {
  window.history.replaceState(null, "", path);
  window.location.reload();
};
