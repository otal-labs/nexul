import { memo } from "react";
import { View } from "react-native";

import { Row } from "@/components/Row";
import { GitMerge, GitPullRequest, GitPullRequestClosed, type Glyph } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import type { ReleaseEntry, ReleasePullRequest } from "@/models/Release";

const prIcon: Record<ReleasePullRequest["state"], Glyph> = { open: GitPullRequest, merged: GitMerge, closed: GitPullRequestClosed };
const prHue: Record<ReleasePullRequest["state"], string> = { open: "text-success", merged: "text-merged", closed: "text-destructive" };

const SHOWN = 2;

interface ReleaseTicketRowProps {
  entry: ReleaseEntry;
  ticketKey: string;
  onOpen: (id: string) => void;
}

// One ticket: its title over its key and who built it, and its pull requests as state marks; the row's name says them all.
export const ReleaseTicketRow = memo(({ entry, ticketKey, onOpen }: ReleaseTicketRowProps) => (
  <Row
    aria-label={[ticketKey, entry.title, entry.developer, ...entry.pull_requests.map((pr) => `#${pr.number} ${pr.title}, ${pr.state}`)].filter(Boolean).join(", ")}
    title={entry.title}
    sub={[ticketKey, entry.developer].filter(Boolean).join(" · ") || undefined}
    trailing={
      <View className="flex-row items-center gap-2.5">
        {entry.pull_requests.slice(0, SHOWN).map((pr) => (
          <View key={`${pr.owner}/${pr.repo}#${pr.number}`} className="flex-row items-center gap-1">
            <Icon as={prIcon[pr.state]} className={`size-4 ${prHue[pr.state]}`} />
            <Text className="text-row tabular-nums text-muted-foreground">#{pr.number}</Text>
          </View>
        ))}
        {entry.pull_requests.length > SHOWN && <Text className="text-row tabular-nums text-muted-foreground">{`+${entry.pull_requests.length - SHOWN}`}</Text>}
      </View>
    }
    onPress={() => onOpen(entry.id)}
  />
));
ReleaseTicketRow.displayName = "ReleaseTicketRow";
