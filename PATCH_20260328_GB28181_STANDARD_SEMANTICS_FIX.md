# Patch 2026-03-28 GB28181 standard semantics fix

1. REGISTER state handling
   - REGISTER 200 OK updates registration freshness on the active-register side.
   - SessionManager checks the configured target peer state instead of an arbitrary first peer.
   - REGISTER now reuses a persistent Call-ID per peer and monotonically increasing CSeq.

2. Catalog subscription behavior
   - Catalog SUBSCRIBE is no longer sent on every repeated REGISTER.
   - Subscription scheduling is gated by subscription freshness.
   - SUBSCRIBE 200 OK refreshes subscription state.

3. NOTIFY / dialog / SIP header behavior
   - SUBSCRIBE-created dialog state keeps local/remote URI, tags, and remote target separately.
   - NOTIFY uses dialog local/remote URI correctly.
   - NOTIFY includes Event and Subscription-State headers.
   - Responses get a To tag if one is missing.
   - Via branch parameters are unique per request.

4. Logging/noise
   - UDP read timeouts are treated as idle polling and no longer warned on every loop.
