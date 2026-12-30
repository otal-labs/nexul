import { useState } from "react";
import { View } from "react-native";

import { SHARE_LINK_DAYS } from "@nexul/client-core/docSharing";

import { ActionButton } from "@/components/action/ActionButton";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { OneTimeAddress } from "@/components/OneTimeAddress";
import { Segments, type Segment } from "@/components/Segments";
import { Text } from "@/components/ui/text";
import { useCreateDocShareLink } from "@/hooks/DocShareLinkHooks";
import { instanceAddress } from "@/lib/instanceAddress";
import { useSessionStore } from "@/stores/sessionStore";

interface ShareLinkCreateProps {
  docId: string;
  projectId: string;
  archived: boolean;
}

const DAYS: Segment<string>[] = SHARE_LINK_DAYS.map((d) => ({ value: String(d), label: String(d), name: d === 1 ? "1 day" : `${d} days` }));

// Makes a link that lasts the picked days; its address shows here once, as the server keeps only its hash.
export const ShareLinkCreate = ({ docId, projectId, archived }: ShareLinkCreateProps) => {
  const create = useCreateDocShareLink(docId);
  const [days, setDays] = useState("30");
  const host = useSessionStore((s) => s.host);
  const address = create.data?.url && instanceAddress(create.data.url, host);
  return (
    <View className="gap-2">
      <Text aria-hidden className="px-2 text-label font-medium text-muted-foreground">
        Expires after (days)
      </Text>
      <Segments label="Expires after (days)" segments={DAYS} value={days} onChange={setDays} className="-mx-3" />
      {create.error && <ErrorDisplay error={create.error} className="px-2" />}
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
      {archived && <Text className="px-2 text-row text-muted-foreground">Restore the doc to share it.</Text>}
      {address && <OneTimeAddress address={address} what="share link" />}
    </View>
  );
};
