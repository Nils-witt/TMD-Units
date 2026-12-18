# Sync between instances

An instance can mirror the units of other instances ("sync remotes"), the same way [TMD-Tiles](https://github.com/Nils-witt/TMD-Tiles) mirrors maps. Mirrored units keep their IDs, show which instance they come from, and can only be changed there: editing, moving or deleting one locally is refused with `409 Conflict`. Their position history is recorded locally as positions arrive. Their status requests (FMS 0, 5 and 9, which wait to be acknowledged instead of changing the status) are mirrored with them; acknowledging one on the mirror acknowledges it on the instance it comes from, as the user the mirror syncs as, and the change comes back through sync.

Each instance has a persistent identity in `KEYS_DIR` (default `./data/keys`), created on first start: a server UUID (`server.uuid`, a UUIDv7; an older random UUID is replaced on start, see [Upgrading](../operations/upgrading.md)) and a 4096-bit RSA key pair (`server.key`, `server.pub`). Keep this directory on persistent storage (in Docker, mount a volume and set `KEYS_DIR`, e.g. `/data/keys`): a new identity has to be registered again on every remote.

To let instance B sync from instance A:

1. On B, open **Sync** and copy the server UUID and public key.
2. On A, open **Users**, pick (or create) a user allowed to read units, and add them under **API keys**: the key ID is B's server UUID, the public key B's.
3. On B, under **Sync**, add A with its URL (e.g. `https://units-a.example.com`).

B then lists A's units right away and every poll interval ("full sync"), and follows A's unit event stream in between, so changes arrive within about a second. Every request is signed with a fresh RS256 JWT (valid 5 minutes, `kid` = B's server UUID) that A checks against the registered public key; A accepts such tokens for up to an hour of lifetime. Units A lists that B has itself (e.g. when both sync from each other) are left alone. A unit that disappears from A is deleted on B; deleting the remote on B keeps its units as ordinary local units. The **Sync** page shows each remote's last full sync and a log of recent activity (kept in memory only).
