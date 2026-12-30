import { useLocalSearchParams } from "expo-router";

import { EmptyState } from "@/components/EmptyState";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Screen, ScreenFill } from "@/components/screen/Screen";
import { Gauge } from "@/components/ui/glyphs";
import { useNotification } from "@/hooks/NotificationHooks";

// A cap notice opens on what happened and where the cap is lifted; the limits are set in the web app alone.
export const RunCapsNoticeScreen = () => {
  const { notice: noticeId } = useLocalSearchParams<{ notice: string }>();
  const { data: notice, isPending } = useNotification(noticeId);
  return (
    <Screen title="Run cap">
      <ScreenFill>
        {isPending && <LoadingDisplay message="Loading the notice" />}
        {!isPending && (
          <EmptyState
            icon={Gauge}
            title={notice?.subject_title ?? "Automatic runs near this month's cap"}
            message="Runs people start are never capped. Raise or remove the cap under Limits on the Agent page in the web app."
          />
        )}
      </ScreenFill>
    </Screen>
  );
};
