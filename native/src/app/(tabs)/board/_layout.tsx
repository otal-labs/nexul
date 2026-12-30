import { AreaGate } from "@/components/AreaGate";
import { TabStack } from "@/components/TabStack";

export const unstable_settings = { initialRouteName: "index" };

export default function BoardLayout() {
  return (
    <AreaGate area="tickets">
      <TabStack />
    </AreaGate>
  );
}
