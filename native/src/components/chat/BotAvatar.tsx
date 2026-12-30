import { useState } from "react";
import { Image, View } from "react-native";

import { Orbit } from "@/components/Orbit";
import { avatarPath, useApiImageSource, useBotMediaSource } from "@/hooks/BotMediaHooks";

export const MESSAGE_FACE = 30;

// The app's own mark on a quiet disc: the Agent's face, turning while it works, and the default every bot starts with.
export const AgentAvatar = ({ live = false, size = MESSAGE_FACE }: { live?: boolean; size?: number }) => (
  <View style={{ width: size, height: size }} className="items-center justify-center rounded-full bg-secondary">
    <Orbit size={Math.round(size * 0.66)} live={live} />
  </View>
);

interface BotAvatarProps {
  src: string | undefined;
  name: string;
}

// A picture that is missing or fails to load shows the app's mark.
export const BotAvatar = ({ src, name }: BotAvatarProps) => {
  const served = useApiImageSource(src?.startsWith("/api/") ? avatarPath(src, MESSAGE_FACE) : undefined);
  const proxied = useBotMediaSource(src);
  const inline = src?.startsWith("data:image/") ? { uri: src } : undefined;
  const [failedSrc, setFailedSrc] = useState<string | undefined>(undefined);
  const source = failedSrc === src ? undefined : (served ?? proxied ?? inline);
  return (
    <>
      {!source && <AgentAvatar />}
      {source && (
        <Image
          accessibilityLabel={`Avatar of ${name}`}
          source={source}
          onError={() => setFailedSrc(src)}
          style={{ width: MESSAGE_FACE, height: MESSAGE_FACE }}
          className="rounded-full bg-secondary"
        />
      )}
    </>
  );
};
