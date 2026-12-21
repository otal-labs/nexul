import { setStringAsync } from "expo-clipboard";
import Check from "lucide-react-native/icons/check";
import Copy from "lucide-react-native/icons/copy";
import { useState } from "react";
import { View } from "react-native";

import { ActionButton } from "@/components/action/ActionButton";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Button } from "@/components/ui/button";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { useCreateDocShareLink } from "@/hooks/DocShareLinkHooks";
import { instanceAddress } from "@/lib/instanceAddress";
import { SHARE_LINK_DAYS } from "@/models/DocShareLink";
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
      {address && <NewAddress address={address} />}
    </View>
  );
};

const NewAddress = ({ address }: { address: string }) => {
  const [copied, setCopied] = useState(false);
  const copy = () =>
    setStringAsync(address).then(
      () => setCopied(true),
      (error: unknown) => console.warn("share link: copy failed", error),
    );
  return (
    <View className="gap-2.5 rounded-xl bg-muted px-4 py-3">
      <Text className="text-row font-medium">Copy this link now. It won&apos;t be shown again.</Text>
      <Text selectable className="font-mono text-xs">
        {address}
      </Text>
      <Button variant="outline" size="sm" className="self-start" onPress={copy}>
        <Icon as={copied ? Check : Copy} size={14} className={copied ? "text-success" : "text-foreground"} />
        <Text>{copied ? "Copied" : "Copy"}</Text>
      </Button>
    </View>
  );
};
