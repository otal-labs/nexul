import { QueuedRunRow } from "@/components/plays/QueuedRunRow";
import { Well } from "@/components/Well";
import { useFetchPlayQueued } from "@/hooks/PlayQueueHooks";

// What this play has waiting in the queue, each with Cancel.
export const PlayQueuedSection = ({ playId }: { playId: string }) => {
  const { data: queued } = useFetchPlayQueued(playId);
  return (
    queued &&
    queued.length > 0 && (
      <Well title="Queued" trailing={String(queued.length)}>
        {queued.map((item) => (
          <QueuedRunRow key={item.id} item={item} title={`Run on a ${item.target_type}`} />
        ))}
      </Well>
    )
  );
};
