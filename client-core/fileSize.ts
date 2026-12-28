const STEPS = [["KB", 0], ["MB", 1], ["GB", 1], ["TB", 1]] as const;

// "812 B", "300 KB", "4.2 MB", "2.3 GB". The next step starts where this one would read 1024.
export const formatBytes = (size: number): string => {
  if (size < 1024) return `${size} B`;
  const at = STEPS.findIndex(([, digits], i) => Number((size / 1024 ** (i + 1)).toFixed(digits)) < 1024);
  const power = at < 0 ? STEPS.length : at + 1;
  const [unit, digits] = STEPS[power - 1]!;
  return `${(size / 1024 ** power).toFixed(digits)} ${unit}`;
};
