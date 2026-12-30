import { AreaGate } from "@/components/AreaGate";
import { TabStack } from "@/components/TabStack";

export const unstable_settings = { initialRouteName: "index" };

export default function DeploysLayout() {
  return (
    <AreaGate area="stacks">
      <TabStack />
    </AreaGate>
  );
}
