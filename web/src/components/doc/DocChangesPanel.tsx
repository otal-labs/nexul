import { DocChangeCard } from "@/components/doc/DocChangeCard";
import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { useFetchDocChangeRequests } from "@/hooks/DocHooks";

interface DocChangesPanelProps {
  docId: string;
}

const waitLine = (n: number) => (n === 1 ? "1 change waits" : `${n} changes wait`);

// The doc page's Changes view in the article's place: each open change request against the live text, oldest first, for someone who may accept it.
export const DocChangesPanel = ({ docId }: DocChangesPanelProps) => {
  const { data, error, isPending } = useFetchDocChangeRequests(docId);
  return (
    <div className="rounded-lg border border-border bg-card p-6 shadow-card sm:p-8">
      <section aria-label="Changes" className="mx-auto min-w-0 max-w-3xl space-y-5">
        {isPending && <LoadingDisplay />}
        {error && <ErrorDisplay error={error} />}
        {data && (
          <header className="space-y-1">
            <h2 className="text-base font-semibold tracking-tight">Changes</h2>
            <p className="text-row text-muted-foreground">
              {waitLine(data.open)} for review. Accepting one saves it as a new version, which History can restore.
            </p>
          </header>
        )}
        {data && !data.can_decide && <EmptyRow>Someone who can edit this doc reviews them here.</EmptyRow>}
        {data?.items.map((change) => <DocChangeCard key={change.id} docId={docId} change={change} current={data.current ?? ""} />)}
      </section>
    </div>
  );
};
