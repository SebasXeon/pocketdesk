# Deploying PocketDesk on Dokploy

PocketDesk is one container with one data volume. Dokploy runs it, puts its Traefik proxy in front, and gets the HTTPS certificate.

## What CI publishes

Every push to `main` that passes the checks publishes an image to GitHub Container Registry:

| Tag | When |
|---|---|
| `ghcr.io/sebasxeon/pocketdesk:latest` | every push to `main` |
| `ghcr.io/sebasxeon/pocketdesk:sha-<7 chars>` | every push to `main` and every tag |
| `ghcr.io/sebasxeon/pocketdesk:1.2.3` and `:1.2` | a `v1.2.3` git tag |

Pull requests run the same checks and build the image but do not publish it.

The first publish creates the package as **private**. To let your VPS pull it without credentials, open the package on GitHub (*your profile → Packages → pocketdesk → Package settings*) and change its visibility to **public**. To keep it private, add GHCR as a registry in Dokploy (*Settings → Registry*) with a personal access token that has `read:packages`.

## Before you start

- A VPS with Dokploy installed, and a domain or subdomain (such as `desk.example.com`) whose DNS A record points to the VPS.
- A key for encrypting stored secrets. Generate it once, keep a copy in your password manager, and never change it: tokens and API keys saved in PocketDesk can only be decrypted with it.

  ```sh
  openssl rand -hex 32
  ```

## Option A: Docker image (recommended)

CI builds the image, so the VPS only pulls it. Builds don't use the server's CPU or RAM.

1. In Dokploy, create a project, then **Create Service → Application**.
2. **General → Provider: Docker.** Image: `ghcr.io/sebasxeon/pocketdesk:latest` (or a version tag such as `:1.0.0`). Save.
3. **Environment:** paste these values and fill them in (`.env.example` explains each one):

   ```
   PD_ENCRYPTION_KEY=<the key you generated>
   PD_PUBLIC_URL=https://desk.example.com
   PD_TRUSTED_PROXY_HEADERS=X-Forwarded-For
   TZ=UTC
   ```

4. **Advanced → Volumes → Add volume:** type *Volume mount*, name `pocketdesk-data`, mount path `/pb_data`. Without it, every redeploy loses all data.
5. **Domains → Add domain:** host `desk.example.com`, path `/`, container port `8090`, HTTPS on, certificate *Let's Encrypt*.
6. **Deploy.** The logs should end with PocketBase's `Server started at http://0.0.0.0:8090`. The container reports healthy once `/api/pd/health` answers.

**Redeploy automatically after each push** (optional):

1. Copy the webhook URL from the service's **Deployments** tab.
2. In GitHub, add it as a repository secret named `DOKPLOY_DEPLOY_WEBHOOK`. It's under *Settings → Secrets and variables → Actions*.
3. CI's `deploy` job then calls it after publishing a new `latest`.

Without the secret, the job does nothing, and you redeploy from Dokploy by hand.

## Option B: build from the repository

Dokploy clones the repo and builds the `Dockerfile` itself. Use this for a fork with changes you haven't published as an image. The build compiles the frontend and the Go binary, so give the VPS at least 2 GB of RAM (or swap).

1. **Create Service → Application**, then **Provider: GitHub** (connect your GitHub account in Dokploy first). Pick the repository and branch `main`. Build type: **Dockerfile**, path `Dockerfile`.
2. Follow steps 3–6 of Option A. Turn on **Auto Deploy** to rebuild on every push.

## Option C: Docker Compose

`docker-compose.yml` in the repo runs the published image with a named volume and log rotation.

1. In Dokploy, **Create Service → Compose**, with the repository as provider and `docker-compose.yml` as the compose path.
2. Set the variables in its **Environment** tab, then add the domain (service `pocketdesk`, port `8090`) and deploy.
3. Set `PD_IMAGE_TAG` to pin a version.

The same file works on any Docker host. There, put a reverse proxy with HTTPS in front of it, because the compose file doesn't publish a port.

## First sign-in

Open a terminal in the running container: in Dokploy, open the service, then **Docker Terminal**, or run `docker exec -it <container> sh` on the VPS.

```sh
# PocketBase dashboard (/_/) account, for low-level data access.
pocketdesk superuser upsert you@example.com 'a-long-unique-password' --dir /pb_data

# Your PocketDesk admin. It prompts for the password.
pocketdesk user add --dir /pb_data --email you@example.com --name You --role admin
```

Sign in at `https://desk.example.com`, then follow the README to connect WhatsApp and set up AI. The WhatsApp callback URL shown in the inbox settings uses `PD_PUBLIC_URL`, so it must be the public HTTPS address.

## Production settings PocketDesk applies

- **Rate limits** are on: PocketBase's defaults for sign-in, record creation, batch and API calls. Tune them in `/_/` under *Settings → Application*. The WhatsApp webhook isn't rate limited: Meta's signature authenticates it.
- **Client IPs:** on every start, `PD_TRUSTED_PROXY_HEADERS` is copied into PocketBase's trusted-proxy setting, so rate limits and logs see the real visitor rather than Traefik. Only set it when a proxy sits in front and overwrites that header; Dokploy's Traefik does.
- **App URL:** on every start, `PD_PUBLIC_URL` is also copied into the app URL, which PocketBase uses in emails.
- **Health check:** the image checks `GET /api/pd/health` every 30 seconds.
- **Non-root:** the container runs as uid 10001.
- **Shutdown:** stopping the container lets running requests and jobs finish. Unfinished jobs are retried after the restart.

## Backups

All data is in the `/pb_data` volume: the SQLite database and uploaded files. Back it up together with `PD_ENCRYPTION_KEY`. Two ways:

- **PocketBase backups:** in `/_/`, *Settings → Backups*. Schedule automatic backups and, ideally, send them to S3-compatible storage (*Settings → Files storage / Backups*). They are consistent snapshots taken while the app runs.
- **Dokploy volume backups:** back up the `pocketdesk-data` volume to an S3 destination you configure in Dokploy.

Test a restore at least once. Start a second service with a copy of the volume and the same key, and check that inbox tokens still work (*Test credentials*).

## Updating

- **With `latest`:** redeploy, or let the webhook do it. Migrations run automatically on start.
- **With version tags:** change the tag and redeploy.
- **Before an upgrade:** take a backup, because migrations can't be rolled back by redeploying an older image.

## Troubleshooting

| Symptom | Cause |
|---|---|
| Container exits with `PD_ENCRYPTION_KEY must be set…` | The key is missing or isn't 32 bytes (64 hex characters). |
| `permission denied` under `/pb_data` | The volume is a bind mount owned by root. Use a named volume, or `chown -R 10001 <host dir>`. |
| Data gone after a redeploy | No volume is mounted at `/pb_data`. |
| Meta can't verify the webhook | `PD_PUBLIC_URL` isn't the public HTTPS domain, or the domain's certificate isn't issued yet. |
| Image pull fails with `denied` | The GHCR package is still private; see *What CI publishes*. |
| Everyone is rate limited together | `PD_TRUSTED_PROXY_HEADERS` isn't set, so every request appears to come from Traefik. |
