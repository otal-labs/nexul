export const UnreadBadge = ({ count }: { count: number }) =>
  count > 0 && (
    <span className="shrink-0 font-mono text-xs leading-none text-muted-foreground tabular-nums">
      {count > 99 ? "99+" : count}
    </span>
  );
