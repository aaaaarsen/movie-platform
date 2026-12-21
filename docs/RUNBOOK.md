# Runbook

All commands run from the `ansible/` directory on your workstation unless stated otherwise.
SSH to the VM: `ssh -i ~/.ssh/shortener_key fedora@<public_ip>` (see `tofu output ssh_command`).

## Health at a glance
| Check | Command |
|---|---|
| Whole platform | `make smoke` |
| Units | `systemctl status movie-app movie-db nginx prometheus grafana` |
| App logs (JSON) | `journalctl -u movie-app -n 100 --no-pager` |
| Database | `sudo podman exec movie-db pg_isready -U movie_user -d movies_db` |
| Dashboards | `https://<public_ip>/grafana/` (user `admin`, password from the vault) |

## Incidents
**API returns 502/503** – `curl -s localhost:8081/ready` on the VM. `db: down` means PostgreSQL:
`systemctl status movie-db`, `journalctl -u movie-db`. Restart order is handled by systemd
(`movie-app` requires `movie-db`): `sudo systemctl restart movie-db movie-app`.

**Bad release** – roll back by redeploying the previous tag: `make deploy TAG=<previous-tag>`
(or run the *Deploy* workflow). The schema migrations are additive; never edit an applied one.

**Locked out of SSH** – fail2ban bans for 1 h; wait, or use the AWS console (EC2 Instance Connect /
SSM) and run `sudo fail2ban-client unban <ip>`. Remember `admin_cidrs` also limits SSH in the security group.

**Disk filling up** – `sudo du -xh /var/lib/containers /var/backups | sort -h | tail`; local backups are
pruned after 7 days, Prometheus keeps 15 days; `sudo podman image prune -a`.

## Backups and recovery
* Daily at ~02:30 UTC (`systemctl list-timers movie-backup.timer`): custom-format `pg_dump`,
  verified with `pg_restore --list`, kept 7 days locally and in the versioned, encrypted S3 bucket
  (30-day lifecycle). The VM uses its IAM role, no access keys are stored.
* Drill (do this regularly): `make restore-test` – restores the newest dump into a scratch database and compares row counts.
* **Restore after data loss** (on the VM):
  ```bash
  sudo systemctl stop movie-app
  aws s3 cp s3://<bucket>/postgres/<file>.dump /tmp/restore.dump      # or use /var/backups/movie
  sudo podman exec movie-db dropdb  -U movie_user movies_db
  sudo podman exec movie-db createdb -U movie_user movies_db
  sudo podman exec -i movie-db pg_restore -U movie_user -d movies_db --no-owner < /tmp/restore.dump
  sudo systemctl start movie-app
  ```

## Secrets
* `ansible/group_vars/all/vault.yml` is encrypted with `ansible-vault`; the vault password lives in
  `ansible/.vault_pass` (git-ignored) and in the `ANSIBLE_VAULT_PASSWORD` GitHub secret.
* Rotate the database password: `ansible-vault edit group_vars/all/vault.yml`, then
  `sudo podman exec movie-db psql -U movie_user -c "ALTER USER movie_user PASSWORD '<new>'"` and `make deploy`.

## Rebuild from scratch
`make recreate` replaces the VM (new instance, same Elastic IP), re-runs every role and the smoke test.
Database contents are restored from S3 using the procedure above.
