import { focusManager, onlineManager, QueryClient, type Query } from "@tanstack/react-query";

// Queries not read since the app or its connection came back; a frame's patch leaves one in, since it lacks what was sent while the socket was closed.
const behind = new WeakSet<object>();

export const isBehind = (query: object): boolean => behind.has(query);

// What nobody has on screen at a return is behind too: a query cached until pushed would otherwise open later on what it held before.
export const followReturns = (client: QueryClient) => {
  const cache = client.getQueryCache();
  cache.subscribe((event) => {
    if (event.type === "updated" && event.action.type === "success" && !event.action.manual) behind.delete(event.query);
  });
  const onReturn = (back: boolean) => {
    if (back) for (const query of cache.getAll()) if (!query.isActive()) behind.add(query);
  };
  focusManager.subscribe(onReturn);
  onlineManager.subscribe(onReturn);
};

export interface ScreenReads {
  client: QueryClient;
  // Reads what the screen missed while it was hidden, once.
  catchUp: () => void;
}

// A client for one screen over the app's own cache, so a return reads the screen in front and marks a hidden one's queries for when it is shown (ADR 0136).
export const screenReads = (app: QueryClient, inFront: () => boolean): ScreenReads => {
  const missed = new Set<object>();
  const onReturn = (query: Query) => {
    if (inFront()) return "always";
    behind.add(query);
    missed.add(query);
    return false;
  };
  const defaults = app.getDefaultOptions();
  const client = new QueryClient({
    queryCache: app.getQueryCache(),
    mutationCache: app.getMutationCache(),
    defaultOptions: { ...defaults, queries: { ...defaults.queries, refetchOnWindowFocus: onReturn, refetchOnReconnect: onReturn } },
  });
  return {
    client,
    catchUp: () => {
      // One that is still behind after a failed read stays, to be asked for when the screen is next shown.
      for (const query of missed) if (!behind.has(query)) missed.delete(query);
      if (missed.size > 0) void client.refetchQueries({ type: "active", predicate: (query) => missed.has(query) }, { cancelRefetch: false });
    },
  };
};
