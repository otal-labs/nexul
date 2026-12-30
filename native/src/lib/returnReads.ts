import { QueryClient, type Query } from "@tanstack/react-query";

// Queries a hidden screen held when the app came back or the connection did, not read since. A frame's patch leaves one in,
// since what was sent while the socket was closed is still missing from it.
const behind = new WeakSet<object>();

export const isBehind = (query: object): boolean => behind.has(query);

// The app has one client whose cache this follows, from the moment it is made.
export const followReturns = (client: QueryClient) =>
  client.getQueryCache().subscribe((event) => {
    if (event.type === "updated" && event.action.type === "success" && !event.action.manual) behind.delete(event.query);
  });

export interface ScreenReads {
  client: QueryClient;
  // Reads what the screen missed while it was hidden, once.
  catchUp: () => void;
}

// A client for one screen over the app's own cache. A return reads what the screen in front holds; a hidden one's queries are
// marked and read when it is shown. TanStack's `subscribed` would read them on every switch instead (ADR 0136).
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
      const late = new Set(missed);
      missed.clear();
      if (late.size > 0) void client.refetchQueries({ type: "active", predicate: (query) => late.has(query) && behind.has(query) }, { cancelRefetch: false });
    },
  };
};
