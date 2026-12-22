import { useState } from "react";
import { View } from "react-native";

import { SHARE_LINK_DAYS } from "@nexul/client-core/docSharing";

import { ActionButton } from "@/components/action/ActionButton";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { OneTimeAddress } from "@/components/OneTimeAddress";
import { Text } from "@/components/ui/text";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { useCreateDocShareLink } from "@/hooks/DocShareLinkHooks";
import { instanceAddress } from "@/lib/instanceAddress";
import { useSessionStore } from "@/stores/sessionStore";

interface ShareLinkCreateProps {
  docId: string;
  projectId: string;
  archived: boolean;
}

// Makes a link that lasts the picked days; its address shows here once, as the server keeps only its hash.
export const ShareLinkCreate = ({ docId, projectId, archived }: ShareLinkCreateProps) => {
  const create = useCreateDocShareLink(docId);
  const [days, setDays] = useState("30");
  const host = useSessionStore((s) => s.host);
  const address = create.data?.url && instanceAddress(create.data.url, host);
  return (
    <View className="gap-3">
      <Text nativeID="share-link-days" className="text-row text-muted-foreground">
        Expires after (days)
      </Text>
      <ToggleGroup
        type="single"
        variant="outline"
        value={days}
        // Pressing the active item reports an empty value; the picked days stay.
        onValueChange={(next) => next && setDays(next)}
        aria-labelledby="share-link-days"
        className="w-full"
      >
        {SHARE_LINK_DAYS.map((d, i) => (
          <ToggleGroupItem key={d} value={String(d)} isFirst={i === 0} isLast={i === SHARE_LINK_DAYS.length - 1} className="min-h-11 flex-1" aria-label={d === 1 ? "1 day" : `${d} days`}>
            <Text>{d}</Text>
          </ToggleGroupItem>
        ))}
      </ToggleGroup>
      {create.error && <ErrorDisplay error={create.error} className="px-0" />}
      <ActionButton
        permission="docs:publish"
        projectId={projectId}
        verb="share docs publicly"
        name="Create link"
        aria-busy={create.isPending}
        disabled={archived || create.isPending}
        onPress={() => create.mutate(Number(days))}
      >
        <Text>{create.isPending ? "Creating…" : "Create link"}</Text>
      </ActionButton>
      {archived && <Text className="text-xs text-muted-foreground">Restore the doc to share it.</Text>}
      {address && <OneTimeAddress address={address} what="share link" />}
    </View>
  );
};
