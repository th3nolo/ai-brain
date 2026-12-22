# Linux operations

## Trust boundaries

Run one service and one private state directory per firm, on local storage. The operating system account, database operator, and policy administrator are trusted. Admins can change walls, including their own clearance. They have no implicit document grant. Each token grants all of its user’s rights until rotated or disabled.

Bind to numeric loopback only. Keep the listener off public networks. For remote clients use an authenticated proxy with TLS, rate limits, restrictive network policy, and redaction of authorization headers and sensitive queries. Never put tokens into URLs, command arguments, or application logs. Review [OWASP’s API guidance](https://cheatsheetseries.owasp.org/cheatsheets/REST_Security_Cheat_Sheet.html) for the surrounding deployment.

Use encrypted volumes and backups. The database contains plaintext documents, identity metadata and wall history. Token digests are stored in place of raw tokens. Audit rows track successful changes in the same transaction as the data. Export them to separately protected storage if the operator must be audited. The [analytics API](../ANALYTICS.md) also logs queries and authenticated handler rejections. Other reads and denials are outside this audit stream.

## Upgrading existing instances

Back up the private state directory before upgrading. The first CLI operation that opens the database or the first service start migrates version 1 to version 2 atomically. Analytics begins with no approvals or grants. Existing walls, resource history, shares, and users stay in place. The previous binary rejects version 2. To roll back, stop the service and restore a verified pre-upgrade backup into a fresh directory. Reconcile changes made since the snapshot.

Dataset grants are attached to the identity until expiry or revocation. Token rotation does not refresh their lifetime. A disabled identity cannot authenticate. If re-enabling a user with a different scope, revoke old grants first.

## Installation

Build on the target distribution with `make test smoke`. Create a dedicated system account and group named `wallcheck` with no interactive login. As an operator with installation privileges, run these commands from the repository root.

```sh
install -m 0755 wallcheck /usr/local/bin/wallcheck
install -m 0644 deploy/wallcheck.service /etc/systemd/system/wallcheck.service
systemd-analyze verify /etc/systemd/system/wallcheck.service
systemctl daemon-reload
systemctl enable --now wallcheck
curl -fsS http://127.0.0.1:8080/healthz
```

The unit creates a private state directory. The process drops ambient capabilities, uses a read-only system filesystem outside its state and temporary directories, and drains requests on SIGTERM. See [systemd.exec](https://www.freedesktop.org/software/systemd/man/latest/systemd.exec.html) for the host controls.

## Provisioning

Run the CLI under the same service identity. Capture new keys in an approved secret store. Each add or rotate operation emits a single token on stdout. Rotate also re-enables a disabled account.

```sh
operator() {
  runuser -u wallcheck -- /usr/local/bin/wallcheck -db /var/lib/wallcheck/wallcheck.db "$@"
}
admin_key=$(operator add-admin policy policy@firm.example)
maya_key=$(operator add maya maya@firm.example)
operator team deal maya
maya_key=$(operator rotate maya)
operator disable maya
```

The `team` command replaces all members in one transaction. A team with no members retains its grants. Reusing that name restores the grants for the new members. Review grants before changing membership. Disabling an account invalidates its token without deleting policy history.

## Recovery and limits

1. Stop writes and take a consistent snapshot with the SQLite CLI under the service identity. For example, run `sqlite3 wallcheck.db ".backup 'snapshot.db'"` in a private location with `umask 077`. Never copy a live main file while omitting its WAL.
2. Verify `sqlite3 snapshot.db 'PRAGMA integrity_check; PRAGMA foreign_key_check;'` returns only `ok`. Test restoration into a fresh private directory with mode 0600 on the database. Keep the existing state and sidecars intact until verification finishes.
3. Before serving a restore, reconcile all policy, team and token changes since the snapshot. Restoring stale grants or credentials can restore revoked access. Check known allowed and denied reads before admitting traffic.
4. Monitor database size, disk capacity, latency, 503s and policy freshness. The service serializes transactions with a 32-request admission limit. Benchmark on representative data before choosing capacity. There is no high-availability failover or automatic policy refresh.

This service relies on declared provenance. It cannot prevent a cleared person from copying data to an unrelated matter. A security review, trusted identity integration, and recovery exercise are necessary before handling live client records.
