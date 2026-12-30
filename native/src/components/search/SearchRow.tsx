
import type { SearchHit, SearchKind } from "@nexul/client-core/search";

import { Row } from "@/components/Row";
import { Box, Brain, FileText, GitPullRequest, type Glyph, Hash, Package, Ticket } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";

// The kinds the phone has a screen for; automations stay on the web.
export const phoneSearchKinds: SearchKind[] = ["ticket", "doc", "pull_request", "stack", "channel", "release", "memory"];

const kindIcon: Partial<Record<SearchKind, Glyph>> = { ticket: Ticket, doc: FileText, pull_request: GitPullRequest, stack: Box, channel: Hash, release: Package, memory: Brain };

interface SearchRowProps {
  hit: SearchHit;
  onPress: (hit: SearchHit) => void;
}

export const SearchRow = ({ hit, onPress }: SearchRowProps) => (
  <Row
    leading={<Icon as={kindIcon[hit.type] ?? FileText} className="size-[18px] text-muted-foreground" />}
    title={hit.type === "channel" ? `#${hit.title}` : hit.title}
    trailing={hit.hint ?? hit.status_label}
    onPress={() => onPress(hit)}
  />
);
