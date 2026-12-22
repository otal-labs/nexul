import { useMutation } from "@tanstack/react-query";

import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { useSignInReturnStore } from "@/stores/signInReturnStore";

interface PreviewVisit {
  containerId: string;
  host: string;
  to: string;
  // Names the browser that asked, the only one the pass opens the preview for.
  asked: string;
}

// The server answers the preview's own address with a pass that opens it once; the page is left for it, with no way back to a
// spent pass.
export const useOpenPreview = () =>
  useMutation({
    mutationFn: requires("stacks:read", async ({ containerId, host, to, asked }: PreviewVisit) =>
      (await api.post<{ url: string }>(`/api/previews/${encodeURIComponent(containerId)}/pass`, { host, to, asked })).data),
    onSuccess: ({ url }) => {
      useSignInReturnStore.getState().clear();
      window.location.replace(url);
    },
  });
