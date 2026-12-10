import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import type { ChainReport } from "@/models/AuditChain";

// The server checks a page per call; the walk follows next to the head. A later page leaves out the start and the
// unchained count, so the first page's stay.
const walk = async (): Promise<ChainReport> => {
  const first = (await api.get<ChainReport>("/api/audit/verify")).data;
  let last = first;
  let checked = first.checked;
  while (last.intact && last.next) {
    last = (await api.get<ChainReport>("/api/audit/verify", { params: { after: last.next } })).data;
    checked += last.checked;
  }
  return { ...first, ...last, checked };
};

export const useCheckAuditChain = () =>
  useMutation({
    mutationFn: requires("audit:read", walk),
    onError: (error) => toast.error(errorMessage(error)),
  });

// The link takes the Bearer token a plain <a href> can't send, so the zip comes down as a blob first.
export const useExportAuditProof = () =>
  useMutation({
    mutationFn: requires("audit:read", async () => {
      const blob = (await api.get<Blob>("/api/audit/proof", { responseType: "blob" })).data;
      const href = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = href;
      a.download = "audit-proof.zip";
      a.click();
      URL.revokeObjectURL(href);
    }),
    onError: (error) => toast.error(errorMessage(error)),
  });
