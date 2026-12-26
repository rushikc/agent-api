# Secrets broker

Store a token (Instagram access token, Stripe key, and so on) in the Mac Keychain with `dev secrets set`, reference it in `devhub.yaml`, and run the app as a **shadow** so the daemon injects the real value into process env. The HTTP API and MCP never return secret values.

`dev` and `devhub` are the same binary.

```mermaid
flowchart LR
  setCmd["dev secrets set"] --> keychain["Keychain service=devhub"]
  yaml["devhub.yaml env keychain://name"] --> daemon
  keychain --> daemon["daemon ResolveMap"]
  shadow["dev up / dev shadow"] --> execEnv["exec-env"]
  execEnv --> daemon
  daemon --> procEnv["process env"]
  procEnv --> app["your app"]
```

## Store a secret

The daemon must be running (`dev daemon status`).

```bash
dev secrets set instagram-token
```

On a TTY this prompts with hidden input. You can also pipe the value on stdin. That writes a generic password with **service** `devhub` and **account** `instagram-token` (`security add-generic-password -U -s devhub -a instagram-token`).

```bash
dev secrets ls                 # names and sources, never values
dev secrets check [project]    # whether refs in that profile resolve
dev secrets rm instagram-token
dev secrets lock               # drop the 15-minute memory cache
```

Other ref schemes in `env` and `e2e.secrets`: `gcp://alias/secret[#version]`, `op://Vault/Item/field` (if `op` is installed).

## Reference it in the project

In the app repo, `devhub.yaml`. The left side is the env var your code reads; the right side is the Keychain account:

```yaml
name: instagram-app
env:
  INSTAGRAM_TOKEN: keychain://instagram-token
shadows:
  - name: api
    command: npm run dev
    port: 3000
```

`env` in the yaml overrides keys from `env_file` if both are set. Put the token in Keychain, not in `.env`.

The app reads the process environment:

```js
const token = process.env.INSTAGRAM_TOKEN
```

```go
token := os.Getenv("INSTAGRAM_TOKEN")
```

Do not `curl` `/v1/secrets` for the value. That endpoint lists names and whether they resolve.

## Run the app so the token is injected

Register the project, then start it as a shadow. Interactive panes (`dev new`) and a normal terminal do **not** get resolved secrets.

```bash
dev project add instagram-app /absolute/path/to/the/app
dev secrets check instagram-app
dev up instagram-app
```

One-off, still using that project's `devhub.yaml` `env`:

```bash
dev shadow instagram-app -- npm run dev
```

tmux runs `devhub exec-env --id <session>` instead of your command. The helper loads resolved env from `GET /v1/sessions/{id}/exec-env`, sets `INSTAGRAM_TOKEN` to the real token, then `exec`s the command.

```bash
dev ls
dev peek instagram-app/api
dev down instagram-app
```

## What the API and MCP expose

| Surface | Secret values |
|---|---|
| `GET /v1/secrets`, MCP `secrets_list` | Names and `ok` only |
| Logs, registry, audit, tmux scrollback, MCP `read_logs` | Scrubbed; exact cached values redacted |
| `GET /v1/sessions/{id}/exec-env` | Resolved env, including values (used by `exec-env`) |

There is no MCP tool that returns a secret value.

## Safety notes

- The unix socket is `~/.devhub/devhub.sock` with mode `0600`. TCP is off by default. Do not enable `api.enable_tcp` to fetch tokens; there is still no get-secret endpoint.
- Anything running **as you** can also read Keychain (`security find-generic-password -s devhub -a instagram-token -w`) or `exec-env` once a session exists.
- `dev secrets set` passes `-w` to `security`, so the value can briefly appear in the process list.
- Keychain is encrypted at rest when the keychain is locked. An unlocked Mac is a token leak; rotate the Instagram (or other) token in the provider dashboard if the machine is stolen while unlocked.
