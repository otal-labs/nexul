import { Trash2Icon } from "lucide-react";
import { useRef } from "react";

import { DocTrashDialog } from "@/components/doc/DocTrashDialog";
import { Button } from "@/components/ui/button";
import { useActionState } from "@/hooks/useActionState";
import { useFetchDocTrash } from "@/hooks/DocTrashHooks";
import { useDocTrashStore } from "@/stores/docTrashStore";

interface DocTrashLinkProps {
  projectId: string;
}

// The foot of the docs list: the way into the trash with how many it holds, for whoever may delete the project's docs;
// it also hosts the trash dialog, whichever control opened it.
export const DocTrashLink = ({ projectId }: DocTrashLinkProps) => {
  const action = useActionState({ permission: "docs:delete", projectId, verb: "open the trash" });
  const { data } = useFetchDocTrash(projectId, action.state === "live");
  const openId = useDocTrashStore((s) => s.projectId);
  const open = useDocTrashStore((s) => s.open);
  const close = useDocTrashStore((s) => s.close);
  const link = useRef<HTMLButtonElement>(null);
  return (
    <>
      {action.state === "live" && (
        <div className="shrink-0 border-t border-border px-2 py-1.5">
          <Button ref={link} variant="ghost" size="sm" className="w-full justify-start gap-2 text-muted-foreground" onClick={() => open(projectId)}>
            <Trash2Icon aria-hidden />
            Trash
            {data && <span className="ml-auto font-mono tabular-nums">{data.total}</span>}
          </Button>
        </div>
      )}
      <DocTrashDialog projectId={projectId} open={openId === projectId} onClose={close} returnFocus={link} />
    </>
  );
};
