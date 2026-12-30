
import type { SearchHit, SearchKind } from "@nexul/client-core/search";

import { Row } from "@/components/Row";
import { Box, Brain, CalendarDays, FileText, GitPullRequest, type Glyph, Hash, Package, Ticket, Workflow } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";

const kindIcon: Record<SearchKind, Glyph> = {
  ticket: Ticket, doc: FileText, pull_request: GitPullRequest, stack: Box, automation: Workflow, channel: Hash, memory: Brain, meeting: CalendarDays, release: Package,
};

interface SearchRowProps {
  hit: SearchHit;
  onPress: (hit: SearchHit) => void;
}

export const SearchRow = ({ hit, onPress }: SearchRowProps) => (
  <Row
    leading={<Icon as={kindIcon[hit.type]} className="size-[18px] text-muted-foreground" />}
    title={hit.type === "channel" ? `#${hit.title}` : hit.title}
    trailing={hit.hint ?? hit.status_label}
    onPress={() => onPress(hit)}
  />
);
