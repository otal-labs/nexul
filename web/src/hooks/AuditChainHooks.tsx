import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";

import { walkAuditChain, type ChainReport } from "@nexul/client-core/auditChain";

import { api, errorMessage } from "@/api/client";

const page = async (after?: number) => (await api.get<ChainReport>("/api/audit/verify", { params: after ? { after } : undefined })).data;

export const useCheckAuditChain = () =>
  useMutation({
    mutationFn: () => walkAuditChain(page),
    onError: (error) => toast.error(errorMessage(error)),
  });

// The link takes the Bearer token a plain <a href> can't send, so the zip comes down as a blob first.
export const useExportAuditProof = () =>
  useMutation({
    mutationFn: async () => {
      const blob = (await api.get<Blob>("/api/audit/proof", { responseType: "blob" })).data;
      const href = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = href;
      a.download = "audit-proof.zip";
      a.click();
      URL.revokeObjectURL(href);
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
