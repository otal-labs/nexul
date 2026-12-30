import { useRouter } from "expo-router";

import type { Runbook } from "@nexul/client-core/deployStates";

import { Row } from "@/components/Row";
import { FileText } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";

// The team's steps for this stack, each opening its doc; linking and removing stay on the web.
export const StackRunbooks = ({ runbooks }: { runbooks: Runbook[] }) => {
  const router = useRouter();
  return runbooks.map((runbook) => (
    <Row
      key={runbook.doc_id}
      inset
      chevron
      aria-label={`Runbook ${runbook.title}`}
      leading={<Icon as={FileText} className="size-[18px] text-muted-foreground" />}
      title={runbook.title}
      lines={2}
      sub={
        runbook.snippet !== "" && (
          <Text numberOfLines={2} className="text-row text-muted-foreground">
            {runbook.snippet}
          </Text>
        )
      }
      onPress={() => router.push(`/more/docs/${runbook.doc_id}`, { withAnchor: true })}
    />
  ));
};
