# iSrvd

English | [简体中文](README_CN.md)

> The name comes from *"it is a server daemon"*: `srv` follows the Linux convention of `/srv`, and `d` stands for daemon. **Pronunciation**: **"I served"** (/ˈaɪ sɜːrvd/).

A lightweight operations panel built with Go + Vue 3. It integrates file management, Docker container orchestration, APISIX/Caddy gateway configuration, a web terminal, GPU monitoring, scheduled tasks and an AI assistant, providing an all-in-one management experience for personal servers and small to medium-sized teams.

## Contents

- [Features](#features)
- [Tech Stack](#tech-stack)
- [Deployment](#deployment)
- [Centralized Management](#centralized-management)
- [Configuration](#configuration)
- [Permissions](#permissions)
- [GPU Monitoring](#gpu-monitoring)
- [Local Development](#local-development)
- [Architecture](#architecture)
- [Security Features](#security-features)
- [License](#license)

## Features

| Module | Capabilities |
| ------ | ------ |
| System Overview | CPU, memory, disk, network, Go runtime and GPU monitoring, with history collection, service availability probing and online upgrade |
| File Management | Browse, upload, download, edit, create/delete directories, rename, change permissions, compress/extract |
| Web Terminal | Shell terminal based on xterm.js, with container terminal access |
| Local Processes | View the host process list (CPU, memory, command line) and kill a process (graceful by default, optional force, audited) |
| SSH Remote Management | Manage hosts and reusable credentials, with password/private key auth, browser terminal and SFTP file management |
| Centralized Management | The same binary runs as standalone, center or managed node via `ISRVD_MODE`; one console manages many servers with node enrollment, node switching and port forwarding, see [Centralized Management](#centralized-management) |
| AI Assistant | Built-in Copilot based on CopilotKit + AG-UI, calling backend APIs through the built-in OpenAPI catalog, with page context, tool cards and write-operation approval; works with any OpenAI-compatible LLM |
| Scheduled Tasks | Cron scheduling; Shell or BAT/PowerShell scripts and executables depending on the platform, plus ephemeral or existing container execution when Docker is available |
| APISIX | Routes, consumers, upstreams, SSL certificates, plugin configs (PluginConfig), plugin list, access authorization |
| Caddy | Routes, HTTP services, Basic Auth, SSL certificates, global options, with raw config editing |
| Docker | Containers, images, networks, volumes, registry management; container files, live logs, resource stats, terminal access; image build/push/pull |
| Swarm | Cluster info, nodes, services, tasks; service logs, forced update, join token management |
| Compose | File editing, Docker Compose / Swarm Stack deploy and redeploy, up to 10 deployment records with encrypted config snapshots, redeploy from historical config |
| Member Management | Multiple users, isolated home directories, route-level permissions, API tokens, TOTP two-factor and passwordless Passkey login |
| System Management | Grouped configuration, operation audit log, resource and application failure alerts with Webhook notifications, OIDC integration, proxy header authentication |
| Mobile | Responsive layout adapted for mobile devices |

## Tech Stack

| Layer | Technology |
| ------ | ------ |
| Backend | Go 1.27+ / Gin / golang-jwt |
| Frontend | Vue 3 / TypeScript / Tailwind CSS / Pinia |
| Terminal | xterm.js |
| Containers | Docker / APISIX / Caddy |
| AI | Any OpenAI-compatible LLM; frontend based on CopilotKit + AG-UI |

## Deployment

Three options: install script (recommended), Docker image, or binary package. The install script targets Linux with systemd and must be run as root.

### Image Variants

| Image | Description |
| ------ | ------ |
| `rehiy/isrvd:slim` | **Default**, isrvd only, suitable for most use cases |
| `rehiy/isrvd:apisix` | isrvd + APISIX, with the API gateway integrated |
| `rehiy/isrvd:caddy` | isrvd + Caddy, with reverse proxy and TLS management integrated |

The CNB pipeline also pushes to the CNB Docker registry at `docker.cnb.cool/<repo-slug>:<tag>`, with the `slim`, `caddy` and `apisix` tags; `slim` also serves as `latest`.
For Docker deployments in mainland China, replace `rehiy/isrvd:<tag>` in the examples below with `docker.cnb.cool/rehiy/isrvd:<tag>`.

APISIX builds and new system installations use `apache/apisix:3.21.0-debian`. Its APISIX Runtime 1.4.3 includes the NGINX 1.31.9 core and the November 18, 2026 security fixes, including CVE-2026-123007 and CVE-2026-123633. The OpenResty version can still display `1.31.8.1`; use the Runtime version and bundled NGINX core to verify the fix. See the [upstream release notes](https://apisix.apache.org/blog/2026/11/20/release-apache-apisix-3.21.0/).

The default administrator account is `admin` / `admin`. Signing in with the default password opens the change-password page. Keep the management interface accessible only from a trusted network until you change the password.

### Script Install (recommended)

Two standalone scripts are provided; neither downloads or loads the other. Both accept `--auto` (default), `--cn`, or `--global` to select the source:

- **System service + component containers (`isrvd-system.sh`)**: isrvd runs as a systemd service. No gateway is selected by default; run `install` without `--components` to install only isrvd. Optionally select `--components caddy|apisix`: `caddy` installs a separate Caddy container without etcd, and `apisix` automatically installs separate APISIX and etcd containers. The homepage lets you deselect a gateway by clicking it again. `--components none` remains accepted for compatibility with existing commands. Standalone etcd and comma-separated component combinations are not supported for new installations; existing owned components remain supported for updates and uninstall. Components use host networking, with admin APIs and etcd bound to `127.0.0.1`, and persist data in `/srv/isrvd` by default. `--data PATH` changes that data root and sets `server.rootDirectory` plus the service working directory; see below for the layout. Docker is not required when no gateway is selected.
- **Fully containerized (`isrvd-docker.sh`)**: prepares Docker, a single-node Swarm and the attachable overlay network `sdnet`, then starts the selected all-in-one `isrvd:tag` image. The default tag is `slim`. Built-in `caddy` and `apisix` tags select their port layouts automatically; use `--variant slim|caddy|apisix` for a custom tag. `install --data PATH` selects the persistent host directory mounted at `/data` for every image layout; the homepage exposes the data root for both script methods, including slim.

```bash
# System service only (default); no Docker required
bash <(curl -fsSL https://isrvd.rehiy.com/install/) install

# System service + Caddy (custom data directory), or APISIX + etcd (default /srv/isrvd)
bash <(curl -fsSL https://isrvd.rehiy.com/install/) install --components caddy --data /mnt/isrvd-data
bash <(curl -fsSL https://isrvd.rehiy.com/install/) install --components apisix

# Fully containerized: select slim / caddy / apisix
bash <(curl -fsSL 'https://isrvd.rehiy.com/install/?script=docker') install --tag slim --data /mnt/isrvd-data
bash <(curl -fsSL 'https://isrvd.rehiy.com/install/?script=docker') install --tag caddy
bash <(curl -fsSL 'https://isrvd.rehiy.com/install/?script=docker') install --tag apisix

# Replace YOUR_PUBLISHED_TAG with a tag already published in the selected registry
bash <(curl -fsSL 'https://isrvd.rehiy.com/install/?script=docker') install --tag YOUR_PUBLISHED_TAG --variant apisix
```

`--caddy` / `--apisix` select separate components in `isrvd-system.sh` and all-in-one images in `isrvd-docker.sh`. The `--systemd` and `--docker` flags are optional in their respective scripts. The main container is named `isrvd`; separate components are named `isrvd-caddy`, `isrvd-apisix` and `isrvd-etcd`.

The data directory must be an absolute non-root path, without `.` or `..` segments, colons, backslashes or control characters, and must not overlap `/usr/local/isrvd`. Both scripts resolve paths using `realpath`; managed configuration and component subpaths must not redirect through symbolic links. New installations store the main configuration in `DATA/isrvd.yml` (0600). The installers migrate managed `DATA/conf/isrvd.yml` files to `DATA/isrvd.yml` when starting a compatible deployment. They check for conflicting files before stopping the service and archive the old file as `conf/isrvd.yml.migrated.*` once the new service starts. Explicit external configuration sources are preserved. Older Docker images and manual container replacements retain support for the old path. New system installations retain `/usr/local/isrvd/config.yml` only as a compatibility symlink; binaries stay in `/usr/local/isrvd`. Business data, audit/monitor/cron file logs, default uploads and Compose projects/history use the selected root. Each component keeps its configuration and data in its own directory, identically for separate components and all-in-one images: `caddy/{caddy.json,config}` (plus certificates/storage), `etcd/`, and `apisix/{apisix.yaml,conf,cert,logs}`. `update` migrates the legacy layout (`conf/components`, `caddy-config`, `conf/caddy.json`, `conf/apisix.yaml`) and removes the old files once the new container is running; all-in-one images also copy them on start. Docker image defaults use `/data` as their working/data directory and relative member home directories. `--data` applies only to new installations and does not migrate existing data. Explicit external absolute paths, Docker daemon storage/named volumes, system journal and etcd key namespaces remain independent; the option never rewrites unrelated services or external mounts.

Use the matching script for updates and uninstall; deployment methods are no longer detected automatically. `isrvd-system.sh update` updates the binary and owned components, restoring the component data directory from their actual bind mounts; inconsistent mounts abort before components are stopped. `isrvd-docker.sh update` rebuilds the main container. Existing configuration is preserved. Docker updates preserve the image tag; use `isrvd-docker.sh update --tag YOUR_PUBLISHED_TAG --variant apisix` to change it. Before replacing an APISIX container, the scripts copy its configuration, certificates and file logs into the selected data root; all-in-one updates preserve existing persistent files and retain a migration snapshot on copy failure. Failed migrations or container replacements restore the previous container. System-service components, including etcd, retain their existing image tags on update. To pick up the new etcd default, install a fresh system-service deployment with APISIX or update an all-in-one APISIX deployment to an image that bundles the new version. Both update scripts restore the actual installed data directory, including Docker's `/data` bind mount and system configuration links; updates never reset it to `/srv/isrvd`. `isrvd-system.sh uninstall` removes the system service and owned components while preserving main configuration and data; legacy local configuration is first copied to `DATA/isrvd.yml` without overwriting an existing file. `isrvd-docker.sh uninstall` removes only the main container and preserves its actual mounted configuration and data directory. Keep independent backups before destructive management operations.

For this APISIX security update, all-in-one deployments must pull an isrvd image rebuilt and published with the new base, then recreate the container with `isrvd-docker.sh update`. Existing system-service deployments must explicitly replace the separate APISIX component with `apache/apisix:3.21.0-debian`, preserving its mounts, environment, network and installer label; `isrvd-system.sh update` alone keeps the old version. Back up APISIX configuration and etcd before upgrading. Every `deployment.admin.admin_key` entry must have an explicit `admin` or `viewer` role and a string key; the supplied templates already comply. If plugin field encryption is enabled, avoid Admin API writes during a rolling upgrade. After 3.21.0 writes values with the new `$ENC$v1$` marker, rolling back to an older version requires restoring the pre-upgrade etcd snapshot; restoring the previous container alone does not restore data. After replacement, verify APISIX startup, authenticated Admin API access and HTTP/HTTPS proxy traffic.

The online endpoint `/install/` (or `?script=systemd`) serves the system-service script; `/install/?script=docker` serves the Docker script. They use separate caches. Release packages contain both scripts; older local installers may reject the new package entries, so use the latest online script for updates.

For systemd + APISIX, optionally provide `ISRVD_APISIX_ADMIN_KEY` through the environment (32-128 letters, digits, `_` or `-`, not numeric-only); otherwise the installer generates it. The script passes the same key to the APISIX container through its environment and writes `apisix.adminKey` in the root-only main configuration (`DATA/isrvd.yml` on new installations, mode 0600), with the Admin URL `http://127.0.0.1:9180/apisix/admin`. It never prints the key or relies on a Go environment override. Updates retain the existing component key and repair the previously missing Admin path and credential without rotating keys from the installer environment. Protect the config file and its backups. APISIX readiness also verifies its authenticated Admin API, so installation fails and rolls back if a preserved configuration does not match the supplied key.

System-service installation validates credentials, component images and the archive before extraction. Later failures or catchable interruptions roll back newly created binaries, links, service files and owned containers while preserving component data, allowing a retry. If a forced termination leaves `isrvd-COMPONENT-update-backup`, subsequent updates stop before stopping the service; verify ownership and restore the backup manually, or use `isrvd-system.sh uninstall` to remove owned normal and backup containers before reinstalling. Built-in `slim` / `latest` / `caddy` / `apisix` tags must match their port layouts: both installation and updates reject a conflicting `--variant`. Custom tags may specify their layout explicitly.

The script reads `ISRVD_MODE` (`server` by default, `center`, or `agent`) from the installer environment. Export it before running `install`; managed nodes also require exported `ISRVD_CENTER_URL` and `ISRVD_NODE_TOKEN`. `ISRVD_CENTER_URL` must be an absolute HTTP(S) URL without path, query string or fragment. `ISRVD_NODE_TOKEN` must be 64–96 characters with no whitespace; tokens created in the center are 86 alphanumeric characters. Installation saves these values in a root-only systemd drop-in (`installer.conf`) or passes them to Docker. A center can create forwarding rules for any available port. Each rule defaults to the controller’s loopback address, `127.0.0.1`. To reach a containerized center from the host, set the rule’s listen IP to `0.0.0.0` and publish the required Docker ports with `install --publish` or `update --publish`; these two flags are accepted only in `center` mode. Updates preserve extra port mappings by default. Use `update --clear-publish` (also center-only) to remove them while keeping the built-in Web and gateway ports. Docker agent installations do not publish port 8080. Updates preserve the installed role. To change roles later, recreate the Docker container or edit the systemd environment and restart.

### Prepare the Network

Not needed when using the install script. For a manual Docker deployment, initialize Swarm first and then create the attachable overlay network:

```bash
docker swarm init
docker network create --driver=overlay --attachable sdnet
```

### Run the Container

| Image | Port mapping | Description |
| ------ | ---------- | ------ |
| `slim` | 8080 → 8080 | isrvd web UI |
| `apisix` | 8080 → 8080, 80 → 9080, 443 → 9443 | isrvd UI; APISIX HTTP / HTTPS proxy |
| `caddy` | 8080 → 8080, 80 → 80, 443 → 443 | isrvd UI; Caddy HTTP / HTTPS proxy |

#### slim (default)

isrvd only, the smallest image, for setups that need file management, Docker/Swarm/Compose, scheduled tasks and the like.

```bash
docker run -d \
  --name isrvd \
  --network sdnet \
  -p 8080:8080 \
  -v /srv/isrvd:/data \
  -v /var/run/docker.sock:/var/run/docker.sock \
  rehiy/isrvd:slim
```

#### apisix (API gateway integrated)

isrvd + APISIX, for setups already using APISIX as the API gateway.

```bash
docker run -d \
  --name isrvd \
  --network sdnet \
  -p 8080:8080 \
  -p 80:9080 \
  -p 443:9443 \
  -v /srv/isrvd:/data \
  -v /var/run/docker.sock:/var/run/docker.sock \
  rehiy/isrvd:apisix
```

#### caddy (reverse proxy integrated)

isrvd + Caddy, for setups needing a reverse proxy, automatic HTTPS (ACME) or unified gateway management.

```bash
docker run -d \
  --name isrvd \
  --network sdnet \
  -p 8080:8080 \
  -p 80:80 \
  -p 443:443 \
  -v /srv/isrvd:/data \
  -v /var/run/docker.sock:/var/run/docker.sock \
  rehiy/isrvd:caddy
```

Caddy's default HTTP service listens on `:80` and `:443`, with automatic HTTPS and redirects disabled. To enable HTTPS, edit the HTTPS behavior of the service under **Caddy → Services**, or edit the **raw config** directly.

### Docker Compose

```yaml
services:
  isrvd:
    image: rehiy/isrvd:slim
    container_name: isrvd
    restart: unless-stopped
    networks:
      - sdnet
    ports:
      - "8080:8080"
    volumes:
      - /srv/isrvd:/data
      - /var/run/docker.sock:/var/run/docker.sock

networks:
  sdnet:
    external: true
```

> **Note**:
>
> - Create the `sdnet` network first (see "Prepare the Network" above); Compose references the existing network via `external: true`
> - Always mount the whole `/data` directory to avoid data loss when the container is recreated

### Binary Deployment

- Directory: `/usr/local/isrvd/`, containing the binary and the config file
- Limitation: cannot reach other containers through the container network

See [Script Install](#script-install-recommended) for the default installation. The installer picks CNB or GitHub by IP; use `--cn` or `--global` to override it.

Run the helper definition, then choose one command below. The installer runs only after a successful download.

```bash
run_isrvd_installer() (
    installer=$(mktemp) || exit 1
    trap 'rm -f -- "$installer"' EXIT
    curl -fsSL https://isrvd.rehiy.com/install/ -o "$installer" && bash "$installer" "$@"
)
```

```bash
run_isrvd_installer install --cn
run_isrvd_installer update
run_isrvd_installer update --global
run_isrvd_installer uninstall
run_isrvd_installer download
```

Binary updates unpack and validate the release before stopping the service. The installer keeps the previous executable and configuration until systemd reports a stable process, and restores them if the replacement fails. A successful update also removes the `*.upgrade-backup` file left by self-upgrades from older versions. Docker updates keep the previous container until the replacement stays running through the initial startup check; on failure, the previous container is restored. If an interrupted update leaves `isrvd-update-backup`, resolve that container before retrying. Use `bash isrvd-system.sh --help` for available commands and options.

The config file location is set via `ISRVD_CONFIG`, see [Configuration](#configuration).

## Centralized Management

One binary, one role selected by the `ISRVD_MODE` environment variable, one console for many servers:

| Mode | Role |
| ------ | ------ |
| `server` (default) | Standalone |
| `center` | Center: serves the web UI, accounts and permissions, accepts managed nodes and forwards requests per node |
| `agent` | Managed node: exposes no inbound port, connects out to the center and executes forwarded requests locally |

```text
Browser ──> center ──┬── pages, accounts, permissions, audit ──> in-process isrvd
                     └── /n/<nodeID>/api/… ──tunnel──> agent (in-process isrvd)
                                                       ▲ the managed node dials out; the center never connects out
```

- **No inbound port needed**: a managed node only needs to reach the center, so it can sit behind NAT or a firewall; after a disconnect it reconnects with exponential backoff
- **Switching node switches the view**: once an authorized member picks a node in the page header, Docker, Swarm, Compose, files, local processes, terminal, scheduled tasks, APISIX, Caddy, SSH/SFTP, system config, audit, metrics and the system overview all act on that node, including live logs, terminal and large file upload/download
- **Center-only modules**: members, permissions, node management and Copilot stay on the center; node operations use the center's login session
- **Shown only when relevant**: the node switcher and the sidebar "集中管控" entry appear in `center` mode for members with `GET /api/node/nodes` permission

### Enrolling a Node

1. Start the center with `ISRVD_MODE=center`.
2. In the center's node management page, click "Add node", enter a name and save the token (shown only once). Copy the installation command from the dialog; the node starts as pending.
3. On the managed host, run that command, or set `ISRVD_MODE=agent`, `ISRVD_CENTER_URL` and `ISRVD_NODE_TOKEN` in the process environment and restart. The first authenticated connection activates the node.

Deployment settings come only from the process environment; YAML, etcd and the config API hold application settings. Protect token environment files with `0600` permissions. Managed hosts cannot enable `tha`. A center without a founder member cannot sign node tokens: the node can still come online, but forwarded requests return `502`.

Permissions, audit, token rules, Docker / systemd deployment, port forwarding and the gateway API are documented in [docs/multi-node.md](docs/multi-node.md); API fields are in [受管节点](docs/references/node/nodes.md).

## Configuration

### Config Sources

Environment variables read by the configuration loader have leading and trailing whitespace removed; blank values use their defaults.

The config location is set by `ISRVD_CONFIG` (blank falls back to the legacy `CONFIG_PATH`, then `./config.yml`), supporting local YAML and etcd (the value remains the same YAML as `config.yml`):

```bash
# reads ./config.yml by default
./isrvd

# local YAML
ISRVD_CONFIG=/data/isrvd.yml ./isrvd

# etcd
etcdctl put /isrvd/config "$(cat /data/isrvd.yml)"
ISRVD_CONFIG="etcd://user:pass@127.0.0.1:2379/isrvd/config?scheme=http&timeout=5s" ./isrvd

# when the etcd key is missing, initialize from the fallback YAML and write it to etcd
ISRVD_CONFIG="etcd://127.0.0.1:2379/isrvd/config?fallback=/data/isrvd.yml" ./isrvd

# full etcd config example
# etcd://user:pass@host1:2379,host2:2379/key?scheme=http&timeout=5s&fallback=/path/config.yml
```

Docker images initialize only the managed `/data/isrvd.yml` (or the legacy `/data/conf/isrvd.yml`). Supply custom configuration and etcd fallback files yourself. With an external configuration source, ensure the APISIX Admin Key matches the iSrvd configuration.

**etcd** credentials are optional and can also be supplied or overridden with `ETCD_USERNAME` / `ETCD_PASSWORD`. A PUT on the config key makes isrvd reload the config, registry and business services; a DELETE is only logged and does not reload. Business data such as scheduled tasks, remote hosts/credentials and the node list is also stored in etcd (keys such as `<config key>/cron-list.yml`, `remote-host.yml`, `remote-cred.yml` and `node-list.yml`); when a business-data key is absent, isrvd imports the file of the same name under `rootDirectory`. Subsequent reads and writes use etcd; local source files remain as import copies. Audit and monitoring logs are written to local disk. Saving the local YAML through the system config API also triggers a reload immediately; editing the YAML on disk directly requires `SIGHUP` or a process restart. The system config API exposes `server.rootDirectory` as read-only, and a hot reload that changes it is rejected to keep the running runtime consistent. Change it in YAML or etcd and restart isrvd to apply it.

### Config Items

See [配置段说明](docs/references/system/config.md#配置段说明) for the meaning of each config section.

## Permissions

Permissions are controlled per route at a fine granularity. The default `AccessPerm` routes require the member to hold the matching full route permission; the Founder is exempt. Some routes additionally require another permission (`ExtraPerm`) or a separate checkbox in the member editor (`ExplicitGrant`). `AccessAuth` routes only require a login, and `AccessAnon` routes allow anonymous access with optional authentication.

**Permission format**: `<METHOD> /api/<module>/<route>` (e.g. `GET /api/docker/containers`, `POST /api/compose/docker`)

**Frontend checks**: use `portal.hasPerm('<METHOD> /api/<route>')` to control the visibility of buttons and actions

> Empty = no `AccessPerm` route permission. `GET /api/account/routes` lists all registered route metadata (plus node-management routes in center mode); a member's granted permissions come from `GET /api/overview/bootstrap`.
>
> Centralized-management node APIs are served by the center gateway. In center mode, `/api/node/...` permissions are listed by `/account/routes` and can be granted to members. Requests forwarded through `/n/<nodeID>/api/...` require the corresponding business route permission; grants apply to all nodes. The gateway strips the caller's credentials and identity headers before tunneling, and the agent re-signs each request with its own founder JWT. WebSocket forwarding checks `Origin` against same-origin and `allowedOrigins`.

Key permission points are described in [docs/permissions.md](docs/permissions.md); the complete list of registered routes is available from `GET /api/account/routes`.

## GPU Monitoring

Automatically detects NVIDIA / AMD / Intel / Apple Silicon GPUs and shows utilization, memory, temperature, power draw and fan speed.

Detection methods, collected metrics and container deployment notes are in [docs/gpu-monitoring.md](docs/gpu-monitoring.md).

## Local Development

### Requirements

- **Go**: 1.27.0 or newer; the minimum version follows `go.mod`. Used for backend services and the CLI build
- **Node.js / npm**: for `webview` frontend development and build (CI uses Node.js 24)
- **Docker**: optional, for debugging Docker, Swarm and Compose features

### Start the Dev Environment

```bash
./develop.sh
```

The dev script automatically:

- **Backend**: copies `config.yml` to `.local.yml` if missing and runs `ISRVD_MODE=center ISRVD_CONFIG=.local.yml go run ./server/cmd/server`, enabling node management and switching during development
- **Frontend**: enters `webview`, installs dependencies and runs `npm run dev`
- **Port cleanup**: tries to free ports `8080` and `3000` before starting
- **Proxy**: the frontend dev server (`3000`) proxies `/api/`, `/openapi/` and the node-scoped `/n/` to `8080`; pages under `/n/<nodeID>/` are served by the frontend build embedded in the backend, so run `npm run build` to see frontend changes in the node view

On Windows:

```bat
develop.bat
```

The Windows script starts the backend in standalone mode using the root `config.yml` and runs `npm run dev`; install the frontend dependencies in `webview` first.

### Build and Checks

`build.sh` embeds the release tag in the binaries at link time. In CI it takes the tag name from the build event (`CNB_BRANCH` / `GITHUB_REF_NAME`); locally it falls back to the nearest reachable Git tag, normalized to a short tag name. It uses `v0.0.0` when no tag is reachable and generates release notes from the available history in that case.

GitHub Actions reads the Go version from `go.mod`; CNB builds images with `golang:1.27-bookworm`. If `GOTOOLCHAIN=local` is set, the locally installed Go must satisfy the minimum version in `go.mod`.

For deployment builds, run `npm ci` in `webview` before `npm run build` (the full `build.sh` already does this). Do not reuse another checkout's `node_modules`: stale dependencies can produce bundles that compile successfully but fail during browser startup. The `prebuild` check rejects missing or incompatible direct dependencies; it does not replace the lockfile-based clean install.

Before replacing a running binary, open the production build in a browser, confirm the login form renders, reload it, and check for uncaught JavaScript errors. HTTP 200 responses for HTML and assets alone do not verify that the application starts.

A scheduled CNB pipeline on `master` (`crontab: 0 3 * * *`, Asia/Shanghai) fast-forwards new commits from the GitHub mirror into CNB `master` once a day. It never force-pushes: if the two branches have diverged, the build fails and asks for a manual merge. Tags and other branches are not synced automatically.

```bash
# full distribution build
./build.sh

# compile check for all backend packages
go test ./...

# Go static analysis
go vet ./...

# frontend type check
(cd webview && npm run lint)

# frontend format and import order check
(cd webview && npm run format:check)

# frontend style consistency check
(cd webview && python3 scripts/review-style.py)

# whitespace and conflict marker check (run in the repository root)
git diff --check
```

> Please read [AGENTS.md](AGENTS.md) before contributing. It defines this repository's code conventions and collaboration guidelines.

## Architecture

Layering boundaries, package-level dependency direction and design principles are in [AGENTS.md](AGENTS.md) section "3) 项目架构"; frontend-specific conventions are in [webview/AGENTS.md](webview/AGENTS.md).

## Security Features

- JWT authentication; config secrets are redacted from API responses and SSH passwords/private keys are encrypted at rest. The APISIX consumer key endpoint is the deliberate exception: it returns the full key only to explicitly granted members, with forced audit and `no-store` caching
- File path validation to prevent directory traversal
- Archive extraction path validation to prevent Zip Slip attacks
- WebSocket connections go through the authentication middleware, accept `?token=` JWT, and check `Origin` against same-origin and `allowedOrigins`
- Fine-grained route-based permissions; route access levels support `0` permission required, `1` login required, `-1` anonymous
- Operation audit log; route audit levels support `0` by method, `-1` ignore, `1` always record; non-GET requests and WebSocket connections are recorded by default
- Trusted header authentication replaces JWT when enabled (`tha.headerName`), trusts only the connection peer IP (never `X-Forwarded-For`) and is forbidden on agents; `tha.trustedCIDRs` defaults to `127.0.0.1/32` and `::1/128`

## License

Released under the **Apache License 2.0**, see [LICENSE](LICENSE).

Third-party component licenses are listed in [NOTICE](NOTICE).
