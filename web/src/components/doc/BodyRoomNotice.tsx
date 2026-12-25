import type { TextRoom } from "@nexul/client-core/textLimits";

interface BodyRoomNoticeProps {
  room: TextRoom;
  /** The last edit was turned away for the length. */
  refused: boolean;
}

const notice = (room: TextRoom, refused: boolean) => {
  if (room === "over") return "Past the 2 MB limit. It saves again once it is under.";
  if (refused) return "That goes past the 2 MB limit.";
  if (room === "near") return "Close to the 2 MB limit.";
  return "";
};

// Stays in view, since what is typed or pasted near the limit may be far from either end of the text.
export const BodyRoomNotice = ({ room, refused }: BodyRoomNoticeProps) => {
  const text = notice(room, refused);
  return (
    <div role="status" className="pointer-events-none sticky bottom-10 z-10">
      {text !== "" && <p className="w-fit rounded-md border bg-(--panel-opaque) px-3 py-2 text-sm shadow-xs">{text}</p>}
    </div>
  );
};
