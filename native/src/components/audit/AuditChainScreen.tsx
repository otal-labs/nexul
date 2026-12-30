import { View } from "react-native";

import { CHAIN_BREAK_REASONS, chainHead, chainProgress, chainRows, type ChainReport } from "@nexul/client-core/auditChain";

import { ActionButton } from "@/components/action/ActionButton";
import { CopyButton } from "@/components/CopyButton";
import { Dot } from "@/components/Dot";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Row } from "@/components/Row";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenScroll } from "@/components/screen/Screen";
import { Well } from "@/components/Well";
import { ShieldCheck } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useCheckAuditChain } from "@/hooks/AuditChainHooks";
import { formatSendTime } from "@/lib/time";

const intactDetail = (r: ChainReport) =>
  [chainRows(r.checked), r.from && `from the checkpoint of ${formatSendTime(r.from.created_at)}`, r.unchained ? `${chainRows(r.unchained)} from before the chain` : undefined]
    .filter(Boolean)
    .join(" · ");

const Verdict = ({ tone, label, detail }: { tone: "success" | "destructive"; label: string; detail: string }) => (
  <View accessible>
    <Row
      inset
      className="items-start"
      leading={<Dot className={tone === "success" ? "mt-[7px] bg-success" : "mt-[7px] bg-destructive"} />}
      title={label}
      sub={<Text className="text-row text-muted-foreground">{detail}</Text>}
    />
  </View>
);

// The head is what a person copies out of Nexul, whole and selectable, so verify.py --expect can check it later.
const Head = ({ head }: { head: string }) => (
  <Well title="Head">
    <View className="gap-2.5 px-4 pb-3">
      <Text selectable className="font-mono text-row">
        {head}
      </Text>
      <View className="flex-row">
        <CopyButton value={head} what="audit chain" label="Copy head" />
      </View>
    </View>
  </Well>
);

const Result = ({ report }: { report: ChainReport }) => (
  <>
    <Well>
      {report.break && <Verdict tone="destructive" label={`Broken at #${report.break.seq}`} detail={`Row ${report.break.id ?? report.break.seq}: ${CHAIN_BREAK_REASONS[report.break.reason]}`} />}
      {report.intact && <Verdict tone="success" label="Intact" detail={intactDetail(report)} />}
    </Well>
    {report.intact && report.head && <Head key={chainHead(report.head)} head={chainHead(report.head)} />}
  </>
);

// The audit log's hash chain, checked on demand; Export proof is a zip for a computer, so it stays on the web.
export const AuditChainScreen = () => {
  const { check, checked } = useCheckAuditChain();
  return (
    <Screen title="Audit log">
      <ScreenScroll>
        <RecordTitle eyebrow="Instance" title="Audit log" meta="Every change through the API and over MCP" />
        <View className="gap-3.5 px-4">
          <Text className="px-1 text-body text-soft-foreground">
            Each row&apos;s hash covers the row before it, so an edited or removed row shows. Copy the head somewhere you trust to check against later.
          </Text>
          <ActionButton permission="audit:read" verb="check the audit chain" name="Check chain" variant="outline" aria-busy={check.isPending} onPress={() => check.mutate()}>
            <Icon as={ShieldCheck} className="size-[18px]" />
            <Text>Check chain</Text>
          </ActionButton>
          {check.isPending && <Text className="px-1 text-label tabular-nums text-muted-foreground">{checked ? chainProgress(checked) : "Checking…"}</Text>}
          {check.error && <ErrorDisplay error={check.error} notFound="You can't read this instance's audit log." className="px-1" />}
          {check.data && <Result report={check.data} />}
          <Text className="px-1 text-row text-muted-foreground">Export proof downloads a zip for a computer, so it stays on the web, under Settings, Instance.</Text>
        </View>
      </ScreenScroll>
    </Screen>
  );
};
