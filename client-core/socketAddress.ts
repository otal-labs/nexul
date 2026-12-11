// A client's own POST /api/auth/socket-tickets, made with its credential in the Authorization header, for a ticket
// that opens one socket.
export type MintSocketTicket = () => Promise<string>;

// A socket's address, resolved anew on every connect, so each connect spends a ticket of its own.
export type SocketAddress = () => Promise<string>;

// The address for one connect: base and query plus a fresh ticket. A credential never goes in an address, which
// proxies and access logs keep; a ticket opens one socket within seconds and is spent.
export const socketAddress =
  (base: string, params: Readonly<Record<string, string | number>>, mint: MintSocketTicket): SocketAddress =>
  async () => {
    const query = new URLSearchParams(Object.entries(params).map(([k, v]) => [k, String(v)]));
    query.set("ticket", await mint());
    return `${base}?${query.toString()}`;
  };
