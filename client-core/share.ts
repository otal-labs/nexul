// "0.4%", "12%": one decimal under 10%, none above, "<0.1%" for a trickle.
export const formatShare = (share: number): string => {
  const percent = share * 100;
  if (percent > 0 && percent < 0.1) return "<0.1%";
  return `${percent >= 10 ? Math.round(percent) : Number(percent.toFixed(1))}%`;
};
