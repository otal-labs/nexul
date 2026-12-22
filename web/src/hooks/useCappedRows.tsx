import { useState, type ReactNode } from "react";

import { Button } from "@/components/ui/button";

const CAP = 10;

// A settings list that grows with use shows ten rows and keeps the rest behind Show N more, so it never buries the cards
// under it.
export const useCappedRows = <T,>(rows: T[]): { shown: T[]; more: ReactNode } => {
  const [all, setAll] = useState(false);
  // A single leftover row is shown rather than hidden behind a button of the same height.
  const hidden = !all && rows.length > CAP + 1 ? rows.length - CAP : 0;
  return {
    shown: hidden > 0 ? rows.slice(0, CAP) : rows,
    more: hidden > 0 && (
      <Button type="button" variant="ghost" size="sm" className="mt-2 -ml-2 text-muted-foreground" onClick={() => setAll(true)}>
        {`Show ${hidden} more`}
      </Button>
    ),
  };
};
