---
title: Quickstart
weight: 20
---

perch works in three ways: run it locally without Corbie, connect a Corbie
workspace to receive and send real mail, or use only the `perch mail` CLI
against an existing IMAP/SMTP server.

## Try locally, no Corbie needed

`perch init` creates a standalone configuration and first account without
contacting Corbie.

```sh
perch init \
  --data-dir ~/.local/share/perch \
  --hostname localhost \
  --email you@example.com
```

It prompts for the account password. Start the server:

```sh
perch serve --config ~/.local/share/perch/perch.yaml
```

This gives you a local mailbox for testing IMAP clients and the read-only CLI
commands. It does not receive mail from the internet or relay outbound mail;
use the Corbie path below for that.

Then [connect a mail client](#connect-a-mail-client).

## Use an existing IMAP/SMTP server

The `perch mail` client does not require `perch serve` or Corbie. Point it at
any standard IMAP and SMTP submission server:

```sh
perch mail search \
  --server imaps://mail.example.com \
  --username you@example.com \
  -q 'unseen' --json

perch mail send \
  --smtp-server smtps://smtp.example.com \
  --from you@example.com \
  --to alice@example.com \
  --subject 'Hello' --body 'Hi Alice'
```

Use `--starttls` for IMAP STARTTLS, or `--smtp-starttls` and
`--smtp-implicit-tls` for SMTP. See [Mail client](../mail/_index.md) for all
connection and credential flags.

## Receive real mail with Corbie

To receive mail from the public internet and send outbound mail, perch uses a
[Corbie](https://corbie.sh) workspace for the public edge: MX,
SPF/DKIM/DMARC, IP reputation, and spam filtering. Corbie is open source under
AGPL-3.0; use a hosted workspace at corbie.sh or self-host it.

### 1. Provision Corbie and generate config

Run `perch setup` with your workspace slug and domain. perch prints a code and
opens the Corbie dashboard so a workspace owner can approve the application.
See [Authorize perch with Corbie](authorize-perch.md) for the approval steps.

```sh
perch setup \
  --config ~/.local/share/perch/perch.yaml \
  --data-dir ~/.local/share/perch \
  --workspace my-workspace \
  --domain example.com \
  --hostname localhost
```

`perch setup` configures your sending domain, Corbie MTA listener and Lua
routing script, inbound route, submission listener, and listener credentials,
then writes `perch.yaml`. Publish the DNS records printed by the wizard, or
pass `--wait` to wait until DNS verifies.

For CI or a terminal without a browser, pass `--token` or set
`CORBIE_API_TOKEN` instead. See
[Use an API token for automation](corbie-api-key.md).

### 2. Create an account and start the server

```sh
perch account add --config ~/.local/share/perch/perch.yaml --email you@example.com
perch serve --config ~/.local/share/perch/perch.yaml
```

## Connect a mail client

Point Thunderbird, Apple Mail, mutt, or any IMAP client at:

| Setting | Value |
| --- | --- |
| IMAP | `127.0.0.1:1143` (plaintext on loopback) |
| SMTP | `127.0.0.1:1587` (plaintext on loopback) |
| Username | `you@example.com` |
| Password | your account password |

To connect from other devices on the LAN, generate a self-signed certificate
with `perch init --self-signed` (IMAPS on `1993`, SMTPS on `1465`) or provide
your own certificate via `--tls-cert` and `--tls-key`. Off-loopback connections
always require TLS.

## Try the command-line client

```sh
# List mailboxes over the local plaintext listener.
perch mail list --server 127.0.0.1:1143 --plaintext --username you@example.com

# Search recent mail.
perch mail search --server 127.0.0.1:1143 --plaintext --username you@example.com \
  --query 'unseen' --json

# Send a message with an attachment (requires the Corbie path above).
perch mail send --smtp-server 127.0.0.1:1587 --smtp-plaintext \
  --from you@example.com --to alice@example.com \
  --subject 'Hello' --body 'See attached.' --attach report.pdf
```

When `--server` or `--smtp-server` is omitted, the matching listener is taken
from `--config`.

## Next steps

- [Configuration](../configuration.md)
- [Mail client](../mail/_index.md)
- [Run as a systemd service](../operations/systemd.md)
- [S3 archival](../storage/s3.md)
