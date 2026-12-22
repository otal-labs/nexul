interface StoredStore {
  persist: { getOptions: () => { name?: string }; rehydrate: () => Promise<void> | void };
}

// Tabs share what a store saves but each holds its own copy and saves all of it, so without this a tab opened earlier
// writes its older copy over what another tab has saved since. The browser sends the event to every tab but the writer.
export const followOtherTabs = (store: StoredStore, mayFollow: () => boolean = () => true) =>
  // Absent where a test runs a store without a browser.
  globalThis.addEventListener?.("storage", (event) => {
    if (event.key === store.persist.getOptions().name && event.newValue !== null && mayFollow()) void store.persist.rehydrate();
  });
