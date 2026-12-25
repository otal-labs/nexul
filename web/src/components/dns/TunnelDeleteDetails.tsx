import type { Tunnel } from "@/models/DNS";

interface TunnelDeleteDetailsProps {
  tunnel: Tunnel;
}

// What the confirm says goes with the tunnel: itself at Cloudflare, and the route and CNAME it created.
export const TunnelDeleteDetails = ({ tunnel }: TunnelDeleteDetailsProps) => (
  <ul className="space-y-1.5 border-y border-border py-3 text-sm">
    <li>
      The tunnel <span className="font-mono">{tunnel.name}</span> at Cloudflare
    </li>
    {tunnel.hostname && (
      <li>
        Its route <span className="font-mono break-all">{tunnel.hostname}</span>
        {!tunnel.record_adopted && " and the DNS record pointing at the tunnel"}
      </li>
    )}
    {tunnel.record_adopted && (
      <li className="text-muted-foreground">
        The DNS record was there before Nexul and {!tunnel.record_before && "stays."}
        {tunnel.record_before && (
          <>
            goes back to {tunnel.record_before.type} <span className="font-mono wrap-anywhere">{tunnel.record_before.content}</span>.
          </>
        )}
      </li>
    )}
  </ul>
);
