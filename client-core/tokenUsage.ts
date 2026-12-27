// Mirrors internal/harness.TokenUsage: every token up to a run's last reply; input includes the cached ones, whose count can be unknown.
export interface TokenUsage {
  input_tokens: number;
  output_tokens: number;
  cached_input_tokens?: number;
}

// Three digits at most: "999", then "1.2k", "12k", "3.4M", "1.1B".
export const cappedCount = (n: number): string => {
  if (n < 1000) return String(n);
  let scaled = n / 1000;
  let unit = "k";
  for (const next of ["M", "B"]) {
    if (scaled < 999.5) break;
    scaled /= 1000;
    unit = next;
  }
  return `${scaled < 9.95 ? scaled.toFixed(1) : Math.round(scaled)}${unit}`;
};

export const tokenTotal = (usage: TokenUsage): string => cappedCount(usage.input_tokens + usage.output_tokens);

// How the total splits: "1.2M in (900k cached), 34k out".
export const tokenSplit = (usage: TokenUsage): string => {
  const cached = usage.cached_input_tokens === undefined ? "" : ` (${cappedCount(usage.cached_input_tokens)} cached)`;
  return `${cappedCount(usage.input_tokens)} in${cached}, ${cappedCount(usage.output_tokens)} out`;
};
