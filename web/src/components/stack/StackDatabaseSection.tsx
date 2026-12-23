import { StackBackupsCard } from "@/components/stack/StackBackupsCard";
import { StackConnectionCard } from "@/components/stack/StackConnectionCard";
import type { Stack } from "@/models/Stack";
import type { StackDatabase } from "@/models/StackDatabase";

interface StackDatabaseSectionProps {
  stack: Stack;
  database: StackDatabase;
}

export const StackDatabaseSection = ({ stack, database }: StackDatabaseSectionProps) => (
  <div className="space-y-6">
    <StackBackupsCard stack={stack} database={database} />
    <StackConnectionCard stack={stack} database={database} />
  </div>
);
