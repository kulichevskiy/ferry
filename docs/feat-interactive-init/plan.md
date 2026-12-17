---
revision: 1
status: accepted
accepted_revision: 1
---
# Delivery

Coordinator acceptance under full-send, [intent](intent.md) and [spec](spec.md) revision 1. One sequential branch and PR. [T01](tickets/T01.md) covers R1–R3 including terminal and enrollment tests. [T02](tickets/T02.md) covers R4 and integrated checks. Preserve independent confirmation before changes to files or login services. Gate publication on Basic and clean remote review.

Implementation notes. The existing transport is device-wide. Keep it when reusing an identity, offer a private deferred draft on new owners and require the member service to be stopped during review. A wizard join persists the existing paused state until first integration. Owners may remember up to 128 refused request IDs by device key. The additive status field `initial` distinguishes an unfinished join from a manually paused group. No wire protocol or database migration. A live port shortage exposed repeated creation of Tailscale HTTP transports in the same polling path used by new owners. Share a LocalAPI client per running app and test repeated polls against an in-memory server.
