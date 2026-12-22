import { useState } from "react";

import { ComposerSection, inlineActionClass } from "@/components/autoplay/ComposerControls";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { PlayCaseRow } from "@/components/play/PlayCaseRow";
import { useFetchPlayCases } from "@/hooks/PlayCaseHooks";
import type { Play } from "@/models/Play";

// The play's saved cases, to see whether new instructions still do what the old ones did.
export const PlayCasesSection = ({ play }: { play: Play }) => {
  const [archived, setArchived] = useState(false);
  const { data, error } = useFetchPlayCases(play.id, archived);

  return (
    <ComposerSection title="Cases">
      {error && <ErrorDisplay error={error} title="Couldn't load the cases." />}
      {data?.items.length === 0 && (
        <p className="text-xs text-muted-foreground @xl:pt-2">
          {archived ? "No archived cases" : "Open a run of this play on a ticket and pick Save as a case, then try new instructions on it here."}
        </p>
      )}
      {data && data.items.length > 0 && (
        <ul>
          {data.items.map((c) => (
            <PlayCaseRow key={c.id} playCase={c} />
          ))}
        </ul>
      )}
      {data && data.total > data.items.length && <p className="text-xs text-muted-foreground">The newest {data.items.length} of {data.total}</p>}
      <button type="button" className={inlineActionClass} onClick={() => setArchived(!archived)}>
        {archived ? "Show live cases" : "Show archived cases"}
      </button>
    </ComposerSection>
  );
};
