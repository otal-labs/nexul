import { setStringAsync } from "expo-clipboard";
import { Stack } from "expo-router";
import Check from "lucide-react-native/icons/check";
import Copy from "lucide-react-native/icons/copy";
import ShieldCheck from "lucide-react-native/icons/shield-check";
import { useState } from "react";
import { ScrollView, View } from "react-native";

import { CHAIN_BREAK_REASONS, chainHead, chainProgress, chainRows, type ChainReport } from "@nexul/client-core/auditChain";

import { ActionButton } from "@/components/action/ActionButton";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { ScreenHeader } from "@/components/ScreenHeader";
import { SettingsCard } from "@/components/SettingsCard";
import { Button } from "@/components/ui/button";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useCheckAuditChain } from "@/hooks/AuditChainHooks";
import { formatSendTime } from "@/lib/time";
import { cn } from "@/lib/utils";

const intactDetail = (r: ChainReport) =>
  [chainRows(r.checked), r.from && `from the checkpoint of ${formatSendTime(r.from.created_at)}`, r.unchained ? `${chainRows(r.unchained)} from before the chain` : undefined]
    .filter(Boolean)
    .join(" · ");

const Verdict = ({ tone, label, detail }: { tone: "success" | "destructive"; label: string; detail: string }) => (
  <View accessible className="gap-1 px-4 py-3">
    <View className="flex-row items-center gap-2">
      <View className={cn("size-2.5 rounded-full", tone === "success" ? "bg-success" : "bg-destructive")} />
      <Text className="text-body font-medium">{label}</Text>
    </View>
    <Text className="text-row text-muted-foreground">{detail}</Text>
  </View>
);

// The head is what a person copies out of Nexul, whole and selectable, so verify.py --expect can check it later.
const HeadRow = ({ head }: { head: string }) => {
  const [copied, setCopied] = useState(false);
  const copy = () =>
    setStringAsync(head).then(
      () => setCopied(true),
      (error: unknown) => console.warn("audit chain: copy failed", error),
    );
  return (
    <View className="gap-2.5 border-t border-border px-4 py-3">
      <Text className="text-row text-muted-foreground">Head</Text>
      <Text selectable className="font-mono text-xs">
        {head}
      </Text>
      <View className="flex-row">
        <Button variant="outline" size="sm" onPress={copy}>
          <Icon as={copied ? Check : Copy} size={14} className={copied ? "text-success" : "text-foreground"} />
          <Text>{copied ? "Copied" : "Copy head"}</Text>
        </Button>
      </View>
    </View>
  );
};

const Result = ({ report }: { report: ChainReport }) => (
  <View className="border-t border-border">
    {report.break && <Verdict tone="destructive" label={`Broken at #${report.break.seq}`} detail={`Row ${report.break.id ?? report.break.seq}: ${CHAIN_BREAK_REASONS[report.break.reason]}`} />}
    {report.intact && <Verdict tone="success" label="Intact" detail={intactDetail(report)} />}
    {report.intact && report.head && <HeadRow key={chainHead(report.head)} head={chainHead(report.head)} />}
  </View>
);

// The audit log's hash chain, checked on demand; Export proof is a zip for a computer, so it stays on the web.
export const AuditChainScreen = () => {
  const { check, checked } = useCheckAuditChain();
  return (
    <ScrollView className="flex-1 bg-background" contentContainerClassName="pb-8">
      <Stack.Screen options={{ title: "Audit log" }} />
      <ScreenHeader eyebrow="Instance" title="Audit log" meta="Every change through the API and over MCP" className="pt-2" />
      <View className="gap-6 px-4">
        <SettingsCard title="Hash chain">
          <View className="gap-3 px-4 py-3">
            <Text className="text-row text-muted-foreground">
              Each row&apos;s hash covers the row before it, so an edited or removed row shows. Copy the head somewhere you trust to check against later.
            </Text>
            <View className="flex-row">
              <ActionButton permission="audit:read" verb="check the audit chain" name="Check chain" variant="outline" size="sm" aria-busy={check.isPending} onPress={() => check.mutate()}>
                <Icon as={ShieldCheck} size={14} className="text-foreground" />
                <Text>Check chain</Text>
              </ActionButton>
            </View>
            {check.isPending && <Text className="font-mono text-xs text-muted-foreground">{checked ? chainProgress(checked) : "Checking…"}</Text>}
          </View>
          {check.error && <ErrorDisplay error={check.error} notFound="You can't read this instance's audit log." className="border-t border-border py-3" />}
          {check.data && <Result report={check.data} />}
        </SettingsCard>
        <Text className="px-1 text-row text-muted-foreground">Export proof downloads a zip for a computer, so it stays on the web, under Settings, Instance.</Text>
      </View>
    </ScrollView>
  );
};
