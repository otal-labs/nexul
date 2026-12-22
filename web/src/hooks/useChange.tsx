import { useMutation, useQueryClient, type MutationFunction, type QueryKey } from "@tanstack/react-query";
import { toast } from "sonner";

import { errorMessage } from "@/api/client";

interface Change<Saved, Input> {
  mutationFn: MutationFunction<Saved, Input>;
  // What the change made old, read again in this order; the change stays pending until all of it is new.
  refresh?: QueryKey[] | ((saved: Saved, input: Input) => QueryKey[]);
  // What the toast says once that is done; without it the screen itself shows the change.
  done?: string | ((saved: Saved, input: Input) => string);
}

// A change sent to the server that says why when it is refused. One that writes the cache itself calls useMutation.
export const useChange = <Saved, Input = void>({ mutationFn, refresh = [], done }: Change<Saved, Input>) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn,
    onSuccess: async (saved, input) => {
      const keys = typeof refresh === "function" ? refresh(saved, input) : refresh;
      for (const queryKey of keys) await client.invalidateQueries({ queryKey });
      const message = typeof done === "function" ? done(saved, input) : done;
      if (message) toast.success(message);
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};
