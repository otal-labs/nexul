import { useMutation } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { toast } from "sonner";

import { walkAuditChain, type ChainReport } from "@nexul/client-core/auditChain";

import { api, errorMessage } from "@/api/client";

const page = async (after?: number) => (await api.get<ChainReport>("/api/audit/verify", { params: after ? { after } : undefined })).data;

// It walks a page per 1,000 rows, so it counts as it goes and stops once the card is gone or Check is pressed again.
export const useCheckAuditChain = () => {
  const [checked, setChecked] = useState(0);
  const stop = useRef<AbortController | null>(null);
  useEffect(() => () => stop.current?.abort(), []);
  const check = useMutation({
    mutationFn: () => {
      stop.current?.abort();
      stop.current = new AbortController();
      setChecked(0);
      return walkAuditChain(page, { onPage: setChecked, signal: stop.current.signal });
    },
    onError: (error) => {
      if (error.name !== "AbortError") toast.error(errorMessage(error));
    },
  });
  return { check, checked };
};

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
