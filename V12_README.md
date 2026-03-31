V12 merged hotfix

Changes:
1. Fixed verify compile gate by restoring controlAck* test constants via compact control header aliases.
2. Shortened compact control wire headers from X-HOS-Control-* to X-HC-* while keeping legacy read compatibility.
3. Normalized compact MESSAGE requests before keepalive classification so transfer management requests no longer fall into Keepalive.
4. Added SIP 200 success response header propagation for request-id/status/stage so upstream can synthesize ResponseEnd from MESSAGE 200 OK even with compact Call-ID.
5. Shortened transfer-management Call-ID on wire to reduce SIP request size.
6. Stripped non-essential fields from transfer management request controls to reduce xfer-open wire size.

Testing note:
Sandbox go test / verify execution was unstable in this session, so this package includes code + tests updates but not a claimed full green run.
