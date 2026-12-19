import GitMerge from "lucide-react-native/icons/git-merge";
import GitPullRequest from "lucide-react-native/icons/git-pull-request";
import GitPullRequestClosed from "lucide-react-native/icons/git-pull-request-closed";
import type { LucideIcon } from "lucide-react-native";
import { Pressable, View } from "react-native";

import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";
import type { ReleaseEntry, ReleasePullRequest } from "@/models/Release";

const prIcon: Record<ReleasePullRequest["state"], LucideIcon> = { open: GitPullRequest, merged: GitMerge, closed: GitPullRequestClosed };
const prHue: Record<ReleasePullRequest["state"], string> = { open: "text-success", merged: "text-merged", closed: "text-destructive" };

interface ReleaseTicketRowProps {
  entry: ReleaseEntry;
  ticketKey: string;
  first: boolean;
  onPress: () => void;
}

// One ticket: its key and title, who built it, and its pull requests as the web's state marks.
export const ReleaseTicketRow = ({ entry, ticketKey, first, onPress }: ReleaseTicketRowProps) => (
  <Pressable role="button" onPress={onPress} className={cn("min-h-14 gap-1 px-4 py-3 active:bg-accent", !first && "border-t border-border")}>
    <Text numberOfLines={2} className="text-body">
      {entry.title}
    </Text>
    <View className="flex-row flex-wrap items-center gap-x-3 gap-y-1">
      {ticketKey !== "" && <Text className="font-mono text-xs text-muted-foreground">{ticketKey}</Text>}
      {entry.developer !== "" && <Text className="text-xs text-muted-foreground">{entry.developer}</Text>}
      {entry.pull_requests.map((pr) => (
        <View key={`${pr.owner}/${pr.repo}#${pr.number}`} accessible aria-label={`#${pr.number} ${pr.title}, ${pr.state}`} className="flex-row items-center gap-1">
          <Icon as={prIcon[pr.state]} size={12} className={prHue[pr.state]} />
          <Text className="font-mono text-xs text-muted-foreground">#{pr.number}</Text>
        </View>
      ))}
    </View>
  </Pressable>
);
