---
revision: 1
status: accepted
accepted_revision: 1
---
# Delivery

[Intent](intent.md) and [spec](spec.md) revision 1. The coordinator accepted a sequential plan with one PR per repository.

1. [T01](tickets/T01.md) covers R1 in the tap. Verify a signed manifest, the public install and a no-op refresh.
2. [T02](tickets/T02.md) covers R2 and R3 in Ferry. Verify isolated package builds, signatures and documentation against the CLI. After Basic CI and review, merge, bootstrap APT, publish the patch release and verify both public upgrades. Keep the existing release available.
