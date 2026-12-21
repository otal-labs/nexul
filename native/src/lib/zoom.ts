export const MIN_ZOOM = 1;
export const MAX_ZOOM = 5;
export const DOUBLE_TAP_ZOOM = 2.5;

export const clampZoom = (scale: number) => {
  "worklet";
  return Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, scale));
};

// How far a zoomed image may slide before its edge leaves the frame's edge: none while it still fits.
export const clampPan = (offset: number, scale: number, shown: number, frame: number) => {
  "worklet";
  const limit = Math.max(0, (scale * shown - frame) / 2);
  return Math.min(limit, Math.max(-limit, offset));
};
