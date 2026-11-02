# CLI

The `rotaseer` binary is also the CLI. `controller` and `server` start the cluster components. Every other command runs locally.

```
Usage: rotaseer <command> [flags]

Cluster components:
  controller     Sync secrets from cloud stores into Kubernetes Secrets
  server         Serve the read-only API and the dashboard

Local files:
  keygen         Create an age identity and print its public recipient
  encrypt        Encrypt the values of a YAML, JSON or dotenv file
  decrypt        Decrypt a file and print it
  edit           Decrypt a file into your editor and encrypt it again

Migration:
  convert eso    Turn ESO manifests into rotaseer manifests

Remote stores:
  get-versions   List the versions of a remote key, without values
  put            Write a new version of a remote key
```

Run `rotaseer <command> --help` for the flags of a command.

## Encrypt a file

```sh
recipient=$(rotaseer keygen -o key.txt)
rotaseer encrypt -r "$recipient" --encrypted-regex '^(data|stringData)$' orders.yaml > orders.enc.yaml
rotaseer decrypt -i key.txt orders.enc.yaml
```

With `orders.yaml`:

```yaml
apiVersion: v1
kind: Secret
metadata:
  name: orders-db
stringData:
  username: orders
  password: change-me
```

`orders.enc.yaml` looks like this. The `enc` value is shortened here.

```yaml
apiVersion: v1
kind: Secret
metadata:
  name: orders-db
stringData:
  username: ENC[AES256_GCM,data:i24D24Lk,iv:5TnsP/S4kA8KW1Bt,tag:9mjLgsXXaGKT5K5LTMR+2g==,type:str]
  password: ENC[AES256_GCM,data:+OFdHKaLFbuO,iv:O+hXM91/ulLnc/wQ,tag:3z4ITYroNKWnl/SI0K1pvA==,type:str]
rotaseer:
  version: 1
  lastModified: "2026-11-02T22:22:36Z"
  encryptedRegex: ^(data|stringData)$
  mac: t0uO6c0s/nEIfu+AD2W+/L9ep6gsS7lMV1fafmqLybY=
  recipients:
    - recipient: age178ujzzajgzq6w3s6wfeaev322lt938zkcamayze3rtlju9qdq38q95j2zr
      enc: YWdlLWVuY3J5cHRpb24ub3JnL3YxCi0+IFgyNTUxOSAw...
```

The encrypted file keeps the top-level `rotaseer` block, so decrypt it before `kubectl apply`.

## Commands

### keygen

`rotaseer keygen [-o file]`

Creates an age X25519 identity. With `-o` it writes a new file with mode 0600, refuses to overwrite one, and prints only the `age1...` recipient. Without `-o` it prints the identity to stdout and `Public key: ...` to stderr.

### encrypt

`rotaseer encrypt -r <recipient> [-r <recipient>...] [--in-place] [--input-type yaml|json|dotenv] [--encrypted-regex re] <file|->`

- Encrypts every value and keeps keys and structure readable.
- Recipients come from `-r`, or from `ROTASEER_AGE_RECIPIENTS`, separated by commas. Duplicates are dropped.
- The format comes from the file name, or from `--input-type`. Use `-` to read stdin, together with `--input-type`.
- `--encrypted-regex` encrypts only the values under keys that match. The other values stay plain but are still covered by the MAC.
- `--in-place` writes the file atomically and keeps its mode.
- Encrypting a file that is already encrypted is an error.

### decrypt

`rotaseer decrypt [-i identity]... [--input-type yaml|json|dotenv] <file|->`

Checks the MAC, decrypts and prints to stdout. It never writes plaintext to disk. The identity file comes from `-i`, which can repeat, or from `ROTASEER_AGE_KEY_FILE`.

### edit

`rotaseer edit [-i identity] [--input-type ...] <file>`

1. Decrypts into a 0600 file inside a private temp folder.
2. Runs `$EDITOR`, `vi` by default, through `sh -c`, so values such as `code --wait` work.
3. If nothing changed, says so and writes nothing.
4. If the edited file no longer parses, asks you to press Enter to edit again.
5. Encrypts again for the same recipients and regex, with a fresh data key.
6. Fills the temp file with zeros and removes it. A terminate signal stops the editor first, so the cleanup still runs.

### convert eso

`rotaseer convert eso [--strict] <file|->`

| ESO | Rotaseer |
|---|---|
| SecretStore | SecretSource |
| ClusterSecretStore | ClusterSecretSource |
| ExternalSecret | SyncedSecret |
| ClusterExternalSecret | One SyncedSecret per namespace in `spec.namespaces` |
| Anything else | Copied as it is |

`kind: List` is expanded. Output goes to stdout. Each field the converter does not read is reported on stderr, followed by a summary line:

```
Not converted: ClusterSecretStore aws-prod: spec.provider.aws.auth.jwt.serviceAccountRef.namespace: not converted, a ClusterSecretSource reads auth objects from the controller namespace
Converted 2 objects, copied 0, skipped 0, 1 issues.
```

`--strict` exits with code 1 when there is any issue. Read every issue before you apply the output.

Cases that are reported and not guessed:

- `dataFrom.find`, `dataFrom.extract` with a version or other options, `rewrite`, templates and per-entry stores.
- A `refreshInterval` of 0, invalid or below 10s. Rotaseer always refreshes, so the default of 1h applies.
- Vault KV v1, and Vault auth other than kubernetes and token.
- AWS services other than Secrets Manager, and an AWS store with no auth. It gets no auth block.
- Azure: a plain `tenantId` is reported, and `tenantIDKey: ""` is left for you to fill in.
- GCP: ESO's `cluster*` fields.
- ClusterExternalSecret namespace selectors. List the namespaces in `spec.namespaces`.
- `ownerReferences` and `finalizers` are not copied.

Every converted SyncedSecret passes the same validation as the CRD. The output is the same on every run.

### get-versions and put

```
rotaseer get-versions --source <source> [-o text|json] <key>
rotaseer put --source <source> [-f file|-] <key>
```

`--source` is a SecretSource or ClusterSecretSource YAML file, or a source in the cluster as `name`, `SecretSource/name` or `ClusterSecretSource/name`.

- `get-versions` lists the versions of a key with dates and stages. It never reads the value.
- `put` writes a new version from `-f` or stdin and prints the new version id. The bytes are written as they are, including a trailing newline from stdin. The value is never printed. For Vault the value must be a JSON object.
- Other flags: `--namespace`, `--controller-namespace` (default `rotaseer`, where ClusterSecretSource auth Secrets live), `--kubeconfig`, `--context`, `--timeout` (default 30s), `--vault-audience` (default `vault`) and `--allow-http-vault` (off by default, for a dev Vault on plain http).
- The Kubernetes client is built only when a source by name or an auth Secret needs it, so a fake source file works offline.
- A `put` to a fake source by name appends the new version to `spec.provider.fake.data` of that source in the cluster, which needs `update` on the SecretSource or ClusterSecretSource. A `put` through a fake source file is refused, because the new version would be lost.
- Auth Secrets are read with your own kubeconfig, so your RBAC applies.

```sh
printf '{"username":"orders","password":"new-value"}' > new-value.json
rotaseer put --source ClusterSecretSource/aws-prod --context prod -f new-value.json prod/orders-db
rotaseer get-versions --source ClusterSecretSource/aws-prod --context prod prod/orders-db
```

## File format

Version 1. The same scheme is used for YAML, JSON and dotenv.

### Keys

- Each file has a random 32-byte data key.
- HKDF-SHA256 derives two keys from it: one for values (info `rotaseer v1 value encryption`) and one for the MAC (info `rotaseer v1 mac`).
- Each recipient gets its own age-wrapped copy of the data key, stored as base64 of the binary age file.
- `edit` and every new `encrypt` use a fresh data key.

### Values

Each leaf value is sealed on its own with AES-256-GCM and a fresh 96-bit nonce, and written as:

```
ENC[AES256_GCM,data:<b64>,iv:<b64>,tag:<b64>,type:str|int|float|bool|time]
```

The additional data is a fixed tag, then the key path, then the type. The path is length-prefixed, and map keys and list indexes are marked differently, so `a.b` never matches `a` then `b`, and `"0"` never matches `[0]`. A value moved to another key fails to decrypt.

### MAC

HMAC-SHA256 over the version, `lastModified`, `encryptedRegex`, the recipient list, and every node in document order. A value adds its path, type, encrypted flag and plaintext. A map or list adds its path, its kind and its length, and a null adds its path and a null marker. So adding a null, an empty map, an empty list or a trailing `- {}` makes the check fail too. Maps, lists and nulls are never encrypted. It is checked before anything is printed. Because the recipient list is covered, swapping in another public key makes the check fail, so `edit` cannot be tricked into encrypting to someone else.

With `--encrypted-regex`, decrypt rejects a plaintext value under a key that should be encrypted.

### Where the metadata goes

- YAML and JSON: a top-level `rotaseer` block with `version`, `lastModified`, `encryptedRegex`, `mac` and `recipients` (`recipient` and `enc`). The `rotaseer` key is reserved.
- Dotenv: trailing comment lines. `encrypted_regex` is written only when one is set.

```
# rotaseer:version=1
# rotaseer:last_modified=2026-11-02T22:22:36Z
# rotaseer:encrypted_regex=<regex>
# rotaseer:mac=<b64>
# rotaseer:recipient=age1...,<b64>
```

### Limits

- Ciphertext length shows the length of each value, as with sops.
- One YAML document per file, and the top level must be a map. Anchors and aliases, complex keys, duplicate keys and tags other than str, int, float, bool, timestamp and null are rejected.
- YAML styles are normalized on decrypt. Strings with a newline come back in literal block style.
- Dotenv quoting is normalized: single quotes when needed, double quotes for newlines. Multi-line quoted dotenv values are not supported.
- Hybrid `age1pq1` recipients are accepted, but `keygen` only creates X25519 identities.
- `edit` cannot clear editor swap or backup files, or copies the filesystem or SSD keeps. If the process is killed with SIGKILL, the 0600 temp folder stays behind.

The demo fixture uses a public age identity. Never encrypt real data to the demo recipient.
