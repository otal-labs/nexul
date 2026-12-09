// An SVG path over slots on a 0 to 100 scale, lifted where no sample reached a slot so a gap never reads as a level;
// a lone sample draws as a one-slot stroke.
export const metricPath = (values: (number | null)[]): string => {
  let path = "";
  let drawing = false;
  values.forEach((value, i) => {
    if (value === null) {
      drawing = false;
      return;
    }
    path += drawing ? `L${i} ${100 - value}` : `M${i} ${100 - value}h1`;
    drawing = true;
  });
  return path;
};

// "70 GB", "7.5 GB": decimal gigabytes, one decimal under ten.
export const formatGigabytes = (bytes: number): string => {
  const gb = bytes / 1e9;
  return `${gb >= 10 ? Math.round(gb) : Number(gb.toFixed(1))} GB`;
};
