import { useQueryClient, type FetchQueryOptions, type QueryKey } from "@tanstack/react-query";
import { useCallback } from "react";

// Starts a screen's read as its row is pressed, so the request is out while the screen is built, and the screen joins it.
// Called on the press and not on the touch, since a touch also starts every scroll.
export const useReadAhead = () => {
  const client = useQueryClient();
  return useCallback(<Data, Key extends QueryKey>(options: FetchQueryOptions<Data, Error, Data, Key>) => void client.prefetchQuery(options), [client]);
};
