---
title: Authorize perch with Corbie
weight: 15
description: Approve perch in the Corbie dashboard with a device code.
---

`perch setup` creates a domain, listeners, listener credentials, an inbound
route, and a routing script in your Corbie workspace. Before it can do that,
Corbie needs you to approve perch for that workspace.

perch uses a **connected application** for this. Corbie's device authorization
flow shows a short code; you approve the application in the dashboard, and the
control plane issues a short-lived access token plus a refresh token. perch
keeps those tokens in memory for the setup run only. It never writes a
control-plane credential to `perch.yaml`.

## Before you start

- You can sign in to the [Corbie dashboard](https://app.corbie.sh).
- You are a **workspace owner or admin**. Operators can see connected
  applications, but only an owner or admin can approve one.
- You know your workspace slug, for example `my-workspace`. It is the
  `--workspace` value you pass to `perch setup`.
- The `perch` connected application is registered on the Corbie installation,
  and its public client ID is built into perch (`perch`). For a staging or
  local Corbie installation, pass `--client-id` or set `CORBIE_CLIENT_ID`.

## 1. Run setup

```sh
perch setup \
  --workspace my-workspace \
  --domain example.com \
  --hostname localhost
```

perch prints an approval address and a code:

```text
Approve perch in your browser:
  https://app.corbie.sh/connect?user_code=ABCD-1234

Code: ABCD-1234

Waiting for approval...
```

On a terminal, perch opens the address automatically. Use `--no-browser` to
only print it.

## 2. Approve the application

1. Open the address and sign in if the dashboard asks.
2. Choose the workspace perch may act on. It must be the same slug you passed
   to `--workspace`.
3. Review the permissions and choose **Approve**.

Corbie can grant fewer permissions than the application requested, so approve
the full list shown below for setup to complete. The installation records the
workspace and the permissions you approved. Approving the code issues perch's
token and lets setup continue.

If perch is already connected to that workspace, Corbie refuses a second
installation. Open the workspace's **Connected applications** page, revoke the
existing `perch` connection, then run `perch setup` again.

## 3. Let setup finish

After you approve the code, perch continues provisioning and writes
`perch.yaml`. The access token is discarded when setup exits.

If the command says the code expired, run `perch setup` again. Codes are short
lived. If it says the workspace is not connected, approve the workspace you
actually passed to `--workspace`.

## Permissions perch requests

The approval screen shows the same list.

| Permission | Used for |
| --- | --- |
| `tenant.read` | Read the workspace before provisioning. |
| `tenant.write` | Apply MTA rate-limit overrides when the `--mta-*` flags are used. |
| `domains.read` | Find an existing sending domain and inbound route, and check DNS verification. |
| `domains.write` | Create the sending domain and inbound route. |
| `listeners.read` | Find existing MTA and submission listeners. |
| `listeners.write` | Create listeners, enable notifications, and configure Rspamd. |
| `rules.read` | Read the listener's current routing script. |
| `rules.write` | Save drafts of the MTA routing script. |
| `rules.publish` | Publish the routing script that applies policies, archives to S3, and drops mail for ingest. |
| `storage_integrations.read` | Find an existing S3 integration. |
| `storage_integrations.write` | Create the S3 integration used by `--storage s3`. |
| `listener_credentials.write` | Mint the listener credentials perch stores in its config. |
| `credentials.write` | Store the S3 secret inside that integration. |
| `offline_access` | Refresh the short-lived access token while setup runs. |

The grant belongs to the approving member and is limited to that workspace. It
never exceeds the permissions you hold yourself. Revoking the connection in the
dashboard stops perch's access on its next API call.

## Revoke a connection

Open the workspace in the Corbie dashboard and select **Connected
applications**. Revoking `perch` takes effect immediately. Running
`perch setup` again asks for a fresh approval.

## Automation

Device approval needs a human. For CI or unattended provisioning, pass a
workspace-scoped API token instead:

```sh
export CORBIE_API_TOKEN=cbt_...
perch setup --workspace my-workspace --domain example.com
```

See [Use an API token for automation](corbie-api-key.md).
