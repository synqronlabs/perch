---
title: Use an API token for automation
weight: 16
description: Create a scoped Corbie workspace API token for perch setup in CI.
---

`perch setup` normally asks a workspace owner or admin to approve perch in the
browser. For CI or other unattended environments, pass a **workspace API
token** instead.

This is a Corbie Control Plane API token (`cbt_...`), not a listener
credential. perch uses it only during setup to create the domain, listeners,
listener credentials, routing script, and inbound route, and never writes it to
`perch.yaml`. The token has a limited set of workspace scopes that you choose
when creating it.

## Before you start

- You can sign in to the [Corbie dashboard](https://app.corbie.sh).
- You know your workspace slug, for example `my-workspace`. It is the
  `--workspace` value you pass to `perch setup`.
- You are a workspace owner or admin so you can create a token with the needed
  scopes.

## 1. Create a workspace API token

1. Open the workspace in the [Corbie dashboard](https://app.corbie.sh).
2. Go to **API tokens** and choose **New API token**.
3. Give it a name such as `perch setup` and an expiration if appropriate.
4. Select the scopes `perch setup` needs:
   - `tenant.read` and `tenant.write`
   - `domains.read` and `domains.write`
   - `listeners.read` and `listeners.write`
   - `rules.read`, `rules.write`, and `rules.publish`
   - `listener_credentials.write`
   - Add `storage_integrations.read`, `storage_integrations.write`, and
     `credentials.write` if you use `--storage s3`.
5. Copy the token when it is shown. Corbie shows it only once.

You can also create one with the API:

```sh
curl -fsS -X POST "https://api.corbie.sh/v1/tenants/my-workspace/api-tokens" \
  -H "Authorization: Bearer $CORBIE_ADMIN_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "name": "perch setup",
    "scopes": [
      "tenant.read", "tenant.write",
      "domains.read", "domains.write",
      "listeners.read", "listeners.write",
      "rules.read", "rules.write", "rules.publish",
      "listener_credentials.write"
    ]
  }'
```

## 2. Use the token with perch

Export the token for the setup command:

```sh
export CORBIE_API_TOKEN='cbt_...'
```

Then run [the quickstart](quickstart.md), or pass `--token` explicitly:

```sh
perch setup --workspace my-workspace --domain example.com --token "$CORBIE_API_TOKEN"
```

To check the token before running setup, ask the control plane for your
workspace:

```sh
curl -fsS "https://api.corbie.sh/v1/tenants/my-workspace" \
  -H "Authorization: Bearer $CORBIE_API_TOKEN"
```

A JSON workspace response means the token and scopes are working. A `401` means
the token is missing, invalid, or revoked. A `403` means it lacks a required
scope.

## Rotate or revoke

Create a replacement token with the same scopes, update `CORBIE_API_TOKEN`,
deploy the new value, then revoke the old token in the dashboard or with
`DELETE /v1/tenants/{slug}/api-tokens/{token_id}`.
