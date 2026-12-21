# Movie Platform — containerized Go service on AWS, fully automated

A production-style deployment of a Go REST API with PostgreSQL on a single Fedora EC2 instance.
Everything is code: **OpenTofu** builds the cloud, **Ansible** configures the host and the containers,
**GitHub Actions** tests, builds and deploys, and a smoke test proves the whole thing works.

```
                Internet
                   │  80/443 only (SSH 22 only from admin_cidrs)
        ┌──────────▼───────────────────────── AWS VPC 10.20.0.0/16 ───────────────┐
        │  Elastic IP ─► EC2 Fedora (IMDSv2, encrypted gp3, SELinux enforcing)     │
        │    nftables (default drop) ─► nginx (TLS, rate limit, headers)           │
        │         ├─► 127.0.0.1:8081  movie-app (Go, read-only, no caps) ──┐       │
        │         └─► 127.0.0.1:3000  Grafana ──► Prometheus ◄─ node-exporter      │
        │                      Podman network "movie-net" (Quadlet / systemd)      │
        │                         movie-db (PostgreSQL 16, no published port) ◄────┘
        │    systemd timer ─► pg_dump ─► verify ─► S3 (versioned, SSE, lifecycle)  │
        └──────────────────────────────────────────────────────────────────────────┘
```

## What is in the repo
| Path | Content |
|---|---|
| `app/` | Go API: CRUD `/api/movies`, `/health` (liveness), `/ready` (DB), `/metrics`; embedded SQL migrations; structured logs; graceful shutdown; unit tests; multi-stage non-root `Dockerfile` |
| `tofu/` | VPC, subnet, IGW, security group, EC2, Elastic IP, IAM role + instance profile, S3 backup bucket; generates the Ansible inventory |
| `ansible/` | Roles `common`, `hardening`, `firewall`, `containers`, `nginx`, `monitoring`, `backup`; playbooks `site`, `destroy`, `smoke_test`, `restore_test` |
| `.github/workflows/` | `ci.yml` (test, lint, validate, build+push image) and `deploy.yml` (manual, approval-gated deploy) |
| `docs/RUNBOOK.md` | Operations: incidents, rollback, backup/restore, secret rotation |

## Security measures
* **Network:** security group allows 80/443 and SSH only from your CIDR (`admin_cidrs` rejects `0.0.0.0/0`); host firewall is default-drop with rate-limited SSH; 8081/5432/9090/3000 are never public; `/metrics` returns 404 at the edge.
* **Host:** SSH keys only, no root login, fail2ban, kernel network sysctls, SELinux must be *Enforcing* (the deploy fails otherwise), IMDSv2 only, encrypted EBS.
* **Containers:** non-root image, read-only root filesystem, all capabilities dropped (database gets back only what its entrypoint needs), `no-new-privileges`, secrets in root-only `0600` env files, database reachable only on the internal Podman network.
* **Secrets:** Ansible Vault; passwords validated for strength; no AWS keys on the VM (IAM role); backups encrypted at rest.
* **Design note:** the nftables table only owns `inet movie_filter` and has no forward-drop chain, because Podman's netavark manages forwarding for containers.

## Quick start
Prerequisites: AWS credentials, OpenTofu ≥ 1.6, Ansible, an SSH key pair, a pushed image
(`make image TAG=1.0.0 && podman push docker.io/aaaaarsen/movie-api:1.0.0`, or let CI do it).

```bash
cp tofu/terraform.tfvars.example tofu/terraform.tfvars      # set admin_cidrs to your IP
cd ansible
ansible-galaxy collection install -r requirements.yml
ansible-vault create group_vars/all/vault.yml                # see vault.yml.example; use `openssl rand -hex 24`
echo '<vault password>' > .vault_pass && chmod 600 .vault_pass
cd .. && make up TAG=1.0.0                                   # infra -> deploy -> smoke test
```

| Command | Purpose |
|---|---|
| `make test` / `make lint` | Go tests / yamllint + ansible-lint + tofu fmt |
| `make deploy TAG=<tag>` | (Re)deploy; idempotent, also used for rollback |
| `make smoke` | ~25 checks: security posture, services, HTTPS API round-trip, closed ports, Prometheus targets |
| `make restore-test` | Backup + restore drill |
| `make recreate` | Replace the VM and rebuild from scratch |
| `make destroy-app` / `make destroy-infra` | Remove the stack / all AWS resources |

## CI/CD
Pull requests run Go vet/tests, `tofu fmt/validate`, yamllint, ansible-lint and playbook syntax checks.
Pushes to `main` and `v*` tags additionally build and push `docker.io/<user>/movie-api:{sha-xxxxxxx,1.2.3,latest}`.
The *Deploy* workflow (manual, `production` environment with required reviewers) runs `site.yml` and `smoke_test.yml` for a chosen tag.
Secrets: `DOCKERHUB_USERNAME`, `DOCKERHUB_TOKEN`, `DEPLOY_SSH_KEY`, `DEPLOY_HOST`, `BACKUP_BUCKET`, `ANSIBLE_VAULT_PASSWORD`.

## API
```bash
curl -k https://<ip>/api/movies
curl -k -X POST https://<ip>/api/movies -d '{"title":"Alien","director":"Ridley Scott","year":1979,"rating":8.5}'
curl -k https://<ip>/api/movies/1
curl -k -X DELETE https://<ip>/api/movies/1
```

## Limitations and next steps
Single VM (no HA); self-signed certificate (swap in Let's Encrypt when a domain is available);
alerts are evaluated but not routed (add Alertmanager); remote OpenTofu state is optional (`tofu/backend.tf.example`);
containers run rootful with dropped capabilities (rootless Quadlet is a possible hardening step).
