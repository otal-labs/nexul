import { memo } from "react";

import { RelativeTime } from "@/components/RelativeTime";
import { Row } from "@/components/Row";
import { FileText } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import type { DocListItem } from "@/models/Doc";

interface DocRowProps {
  doc: DocListItem;
  onPress: (doc: DocListItem) => void;
}

const DocRowView = ({ doc, onPress }: DocRowProps) => (
  <Row
    lines={2}
    leading={<Icon as={FileText} className="size-[18px] text-muted-foreground" />}
    title={doc.title}
    trailing={
      <Text className="text-row tabular-nums text-muted-foreground">
        <RelativeTime iso={doc.updated_at} />
      </Text>
    }
    onPress={() => onPress(doc)}
  />
);

export const DocRow = memo(DocRowView);
