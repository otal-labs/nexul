import { useState } from "react";

import { avatarFill } from "@nexul/client-core/avatarFill";

interface ReviewerAvatarsProps {
  names: string[];
  // Whether the names are GitHub logins; anyone may hold the same one there as a reviewer has on another host.
  github: boolean;
}

// A GitHub login has its picture there (same as PersonAvatar); per-avatar failed state so one 404 doesn't degrade the whole stack.
const AvatarFace = ({ name, github }: { name: string; github: boolean }) => {
  const [failed, setFailed] = useState(!github);

  return (
    <>
      {failed && (
        <span className="flex size-full items-center justify-center text-white" style={{ backgroundColor: avatarFill(name) }}>
          {name.charAt(0).toUpperCase()}
        </span>
      )}
      {!failed && (
        <img
          src={`https://github.com/${name}.png`}
          alt=""
          referrerPolicy="no-referrer"
          onError={() => setFailed(true)}
          className="size-full rounded-full object-cover"
        />
      )}
    </>
  );
};

// Each avatar is independently focusable (aria-label carries the name), so the name popover works via keyboard too.
export const ReviewerAvatars = ({ names, github }: ReviewerAvatarsProps) => {
  const avatars = names.filter((name) => name.trim().length > 0);
  if (avatars.length === 0) return null;

  return (
    <div
      role="group"
      aria-label={`${avatars.length} reviewer${avatars.length === 1 ? "" : "s"}`}
      className="flex items-center -space-x-1"
    >
      {avatars.map((name, index) => (
        <span key={`${name}-${index}`} className="group/avatar relative">
          <span
            tabIndex={0}
            aria-label={name}
            className="flex size-5 items-center justify-center overflow-hidden rounded-full bg-secondary text-initial font-semibold text-secondary-foreground ring-2 ring-background transition-transform duration-150 ease-out hover:z-10 hover:scale-110 focus-visible:z-10 focus-visible:scale-110"
          >
            <AvatarFace name={name} github={github} />
          </span>
          <span
            aria-hidden="true"
            className="pointer-events-none absolute -top-8 left-1/2 z-20 -translate-x-1/2 translate-y-1 scale-95 rounded-md border border-border bg-popover px-2 py-1 text-xs whitespace-nowrap text-popover-foreground opacity-0 shadow-elevated transition-[opacity,translate,scale] duration-150 ease-out group-hover/avatar:translate-y-0 group-hover/avatar:scale-100 group-hover/avatar:opacity-100 group-focus-within/avatar:translate-y-0 group-focus-within/avatar:scale-100 group-focus-within/avatar:opacity-100"
          >
            {name}
          </span>
        </span>
      ))}
    </div>
  );
};
