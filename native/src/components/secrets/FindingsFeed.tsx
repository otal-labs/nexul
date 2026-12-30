import { LegendList } from "@legendapp/list/react-native";
import type { ReactElement } from "react";

import type { SecretFinding } from "@nexul/client-core/secretFindings";

import { FindingRow } from "@/components/secrets/FindingRow";
import { useScreenList } from "@/components/screen/Screen";

interface FindingsFeedProps {
  findings: SecretFinding[];
  header: ReactElement;
  footer: ReactElement;
}

const findingKey = (finding: SecretFinding) => finding.id;
const renderItem = ({ item }: { item: SecretFinding }) => <FindingRow finding={item} />;

export const FindingsFeed = ({ findings, header, footer }: FindingsFeedProps) => {
  const { progressViewOffset: _, ...list } = useScreenList();
  return (
    <LegendList
      {...list}
      className="flex-1"
      data={findings}
      keyExtractor={findingKey}
      renderItem={renderItem}
      estimatedItemSize={220}
      ListHeaderComponent={header}
      ListFooterComponent={footer}
    />
  );
};
