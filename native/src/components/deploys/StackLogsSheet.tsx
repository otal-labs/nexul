import { useLocalSearchParams, useRouter } from "expo-router";

import { Dot } from "@/components/Dot";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Row } from "@/components/Row";
import { SheetBody } from "@/components/SheetBody";
import { SheetTitle } from "@/components/SheetTitle";
import { Well } from "@/components/Well";
import { useFetchStackServices } from "@/hooks/StackHooks";
import { containerStatusDot } from "@/models/Stack";

// Whose logs, for a stack that runs more than one service.
export const StackLogsSheet = () => {
  const router = useRouter();
  const { stackId } = useLocalSearchParams<{ stackId: string }>();
  const { data: services, error } = useFetchStackServices(stackId);
  const open = (service: string) => {
    router.back();
    router.push({ pathname: "/deploys/stack/[id]/logs/[service]", params: { id: stackId, service } });
  };
  return (
    <SheetBody>
      <SheetTitle title="Logs" />
      {error && <ErrorDisplay error={error} />}
      {services && (
        <Well className="mx-3 bg-popover-card">
          {services.map((service) => (
            <Row key={service.id} inset chevron leading={<Dot className={containerStatusDot(service.status)} />} title={service.name} onPress={() => open(service.name)} />
          ))}
        </Well>
      )}
    </SheetBody>
  );
};
