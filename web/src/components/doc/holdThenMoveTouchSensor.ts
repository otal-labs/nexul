import { TouchSensor, type SensorProps, type TouchSensorOptions } from "@dnd-kit/core";

type TouchSensorProps = SensorProps<TouchSensorOptions>;

// A drop back on the row it left would follow the link with a full page load: dnd-kit stops the click but not its default.
export const swallowNextClick = () => {
  const stop = (event: MouseEvent) => event.preventDefault();
  window.addEventListener("click", stop, { capture: true, once: true });
  setTimeout(() => window.removeEventListener("click", stop, { capture: true }));
};

const MOVE = 4;

// The hold only arms the drag and the first real move starts it, so a still hold stays the row's long-press menu.
const holdThenMove = (props: TouchSensorProps): TouchSensorProps => {
  let heldAt: { x: number; y: number } | null = null;
  let started = false;
  return {
    ...props,
    onStart: (coordinates) => {
      heldAt = coordinates;
    },
    onMove: (coordinates) => {
      if (started) {
        props.onMove(coordinates);
        return;
      }
      if (!heldAt || props.activeNode.node.current?.dataset.state === "open") return;
      if (Math.hypot(coordinates.x - heldAt.x, coordinates.y - heldAt.y) < MOVE) return;
      started = true;
      props.onStart(heldAt);
      props.onMove(coordinates);
    },
    onEnd: () => {
      if (heldAt && !started) swallowNextClick();
      props.onEnd();
    },
  };
};

export class HoldThenMoveTouchSensor extends TouchSensor {
  constructor(props: TouchSensorProps) {
    super(holdThenMove(props));
  }
}
