import { personLabel } from "@nexul/client-core/person";
import type { DocShareLink } from "@nexul/client-core/docSharing";
import { useState } from "react";
import { View } from "react-native";

import { ActionButton } from "@/components/action/ActionButton";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { useRevokeDocShareLink } from "@/hooks/DocShareLinkHooks";
import { usePersonLookup } from "@/hooks/PeopleHooks";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { cn } from "@/lib/utils";
import { formatDayLabel } from "@/lib/time";

interface ShareLinkRowProps {
  link: DocShareLink;
  projectId: string;
  first: boolean;
}

// One live link: who made it and when, when it stops working, the last day it was opened, and Revoke, which asks first.
export const ShareLinkRow = ({ link, projectId, first }: ShareLinkRowProps) => {
  const maker = personLabel(usePersonLookup(useCurrentWorkspaceId())(link.created_by));
  const revoke = useRevokeDocShareLink(link.doc_id);
  const [confirming, setConfirming] = useState(false);
  // A UTC day read at noon stays the same day in every time zone a person is in.
  const opened = link.last_used_on ? `Last opened ${formatDayLabel(`${link.last_used_on}T12:00:00Z`)}` : "Not opened yet";
  return (
    <View className={cn("gap-2 px-4 py-3", !first && "border-t border-border")}>
      <Text className="text-row">
        Made by {maker} · {formatDayLabel(link.created_at)}
      </Text>
      <Text className="text-xs text-muted-foreground">
        Expires {formatDayLabel(link.expires_at)} · {opened}
      </Text>
      {revoke.error && <ErrorDisplay error={revoke.error} className="px-0" />}
      {!confirming && (
        <ActionButton permission="docs:publish" projectId={projectId} verb="revoke share links" name="Revoke" variant="outline" size="sm" className="self-start" onPress={() => setConfirming(true)}>
          <Text>Revoke</Text>
        </ActionButton>
      )}
      {confirming && (
        <View className="gap-2">
          <Text className="text-xs text-muted-foreground">Anyone holding it gets a missing page from now on.</Text>
          <View className="flex-row flex-wrap gap-2">
            <Button size="sm" variant="destructive" aria-busy={revoke.isPending} disabled={revoke.isPending} onPress={() => revoke.mutate(link.id)}>
              <Text>{revoke.isPending ? "Revoking…" : "Revoke link"}</Text>
            </Button>
            <Button size="sm" variant="outline" disabled={revoke.isPending} onPress={() => setConfirming(false)}>
              <Text>Keep it</Text>
            </Button>
          </View>
        </View>
      )}
    </View>
  );
};
