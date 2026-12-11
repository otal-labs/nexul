import { z } from "zod";

// The page's Content-Security-Policy allows no eval, and a schema probes for it as it is made: this runs before any
// other module makes one, so no load reports a violation.
z.config({ jitless: true });
