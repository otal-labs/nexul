type Get = (url: string, ...rest: unknown[]) => Promise<{ data: unknown }>;

interface Row {
  status: string;
  created_at: string;
}

// Answers a stack's deploy window as the server pages it, from the whole history get serves for the bare route.
export const pagedDeploys =
  (get: Get): Get =>
  async (url, ...rest) => {
    const match = /^(\/api\/stacks\/[^/?]+\/deploys)\?(.*)$/.exec(url);
    if (!match) return get(url, ...rest);
    const q = new URLSearchParams(match[2]);
    const { data } = await get(match[1]!, ...rest);
    // A window a test wrote out itself, for what a history does not say.
    if (data && typeof data === "object" && "items" in data) return { data };
    const history = [...(Array.isArray(data) ? (data as Row[]) : [])].sort((a, b) => b.created_at.localeCompare(a.created_at));
    const kept = history.filter((d) => !q.get("status") || d.status === q.get("status"));
    const offset = Number(q.get("offset") ?? 0);
    const items = kept.slice(offset, offset + Number(q.get("limit")));
    const healthy = history.find((d) => d.status === "healthy") ?? null;
    return { data: { items, total: kept.length, last_healthy: healthy, rollback_to: healthy } };
  };
