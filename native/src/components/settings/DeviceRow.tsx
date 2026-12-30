import { Pressable } from "react-native";

import { RelativeTime } from "@/components/RelativeTime";
import { Row } from "@/components/Row";
import { Monitor, Smartphone, X } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import type { Session } from "@/models/User";

const PHONE_PLATFORMS = ["Android", "iOS"];

export const deviceLabel = (session: Session) => [session.platform, session.label].filter(Boolean).join(" · ");

interface DeviceRowProps {
  session: Session;
  onSignOut?: () => void;
}

export const DeviceRow = ({ session, onSignOut }: DeviceRowProps) => {
  const phone = session.client === "phone" || PHONE_PLATFORMS.includes(session.platform);
  const label = deviceLabel(session);
  return (
    <Row
      inset
      className={onSignOut ? "pr-1.5" : undefined}
      leading={<Icon as={phone ? Smartphone : Monitor} className="size-[21px] text-soft-foreground" />}
      title={label}
      sub={
        <Text numberOfLines={1} className="text-row text-muted-foreground">
          {session.ip} · {session.current ? "active now" : <RelativeTime iso={session.last_active_at} />}
        </Text>
      }
      trailing={
        (session.current && "This phone") ||
        (onSignOut && (
          <Pressable role="button" accessibilityLabel={`Sign out ${label}`} onPress={onSignOut} className="size-11 items-center justify-center rounded-full active:bg-accent">
            <Icon as={X} className="size-[18px] text-muted-foreground" />
          </Pressable>
        ))
      }
    />
  );
};
