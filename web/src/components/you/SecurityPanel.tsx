import { LoadingDisplay } from "@/components/LoadingDisplay";
import { PersonalAccessTokensSection } from "@/components/settings/PersonalAccessTokensSection";
import { ConnectDeviceCard } from "@/components/you/ConnectDeviceCard";
import { DevicesFeed } from "@/components/you/DevicesFeed";
import { useListPATs, useListSessions } from "@/hooks/AuthHooks";
import { answered } from "@/lib/queryAnswered";

// One page in the order of the job: who is signed in, what can act as you, then connecting a new device.
export const SecurityPanel = () => {
  const sessions = useListSessions();
  const tokens = useListPATs();
  // One loader until both lists are in, so neither card grows or shrinks under the one that loaded first.
  const pending = !answered(sessions) || !answered(tokens);
  return (
    <>
      {pending && <LoadingDisplay />}
      {!pending && (
        <>
          <DevicesFeed />
          <PersonalAccessTokensSection />
          <ConnectDeviceCard />
        </>
      )}
    </>
  );
};
