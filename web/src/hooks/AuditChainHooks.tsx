import { useMutation } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { toast } from "sonner";

import { walkAuditChain, type ChainReport } from "@nexul/client-core/auditChain";

import { api, errorMessage } from "@/api/client";
import { downloadFile } from "@/hooks/AttachmentHooks";
import { useChange } from "@/hooks/useChange";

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

export const useExportAuditProof = () => useChange({ mutationFn: () => downloadFile("/api/audit/proof", "audit-proof.zip") });
