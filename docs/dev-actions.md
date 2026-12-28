# Dashboard actions on the local k3d cluster

The dashboard shows live Sync and Restart buttons only when the server runs with actions on. That needs an OIDC sign in. The e2e cluster `rotaseer-e2e` has neither, so the buttons are disabled there. `scripts/dev-actions.sh` adds both for local use.

Local use only. It uses a fixed dev password and plain http. Never run it against a real cluster.

## Use it

```sh
scripts/dev-actions.sh up
```

Open `http://localhost:8080` and sign in as:

- user: `dev@rotaseer.local`
- password: `rotaseer`

Use `localhost`, not `127.0.0.1`. Sign in sends the browser back to `http://localhost:8080/auth/callback`.

Running `up` twice is safe. It reuses the generated keys and only restarts Dex when its config changed.

## What it does

1. Pulls and imports the Dex image into k3d if the node does not have it.
2. Writes a client secret, a session key and the bcrypt hash of the dev password into `.dev-actions/` (gitignored, mode 600).
3. Applies `deploy/e2e/dex.yaml` in namespace `dex`. The placeholders are filled in at apply time.
4. Adds `coredns-custom` in `kube-system` and checks from a throwaway pod that the Dex name resolves to the Dex Service.
5. Applies `deploy/e2e/dev-rbac.yaml`: a Role and RoleBinding for the dev user in `checkout`, `billing` and `legacy`.
6. Creates the Secret `rotaseer-dashboard` in `rotaseer`.
7. Runs `helm upgrade rotaseer deploy/helm/rotaseer --reuse-values -f scripts/dev-actions-values.yaml` and waits for the server rollout. The chart is not changed.
8. Starts port-forwards `8080` to `svc/rotaseer-server:80` and `5556` to `svc/dex`, with pid files in `.dev-actions/`.
9. Checks that `GET /api/v1/me` says `actions: true`, that the dev user can patch SyncedSecrets and Deployments, and that the dev user cannot get Secrets.

If port 8080 or 5556 is already held by a process the script did not start, it leaves that process alone and uses the port as it is. The check in step 9 then tells you if it points at the right pod. The forward of `kind-integration.sh` on 18080 is never touched.

## The issuer trick

The browser and the server pod must use the same issuer URL: `http://dex.rotaseer.localhost:5556`.

- In the browser, `*.localhost` resolves to the loopback address, and the `5556` port-forward reaches Dex.
- In the cluster, the CoreDNS rewrite `dex.rotaseer.localhost -> dex.dex.svc.cluster.local` sends the server pod to the Dex Service, which listens on 5556 too.

No hosts file change and no ingress.

## The no-groups limit

Dex static users have no groups. The chart sets `groupsClaim` to empty, so the server impersonates the user by name only. `server.actions.impersonate.users` lists `dev@rotaseer.local`, and the Roles bind that user directly. A real issuer with groups should use `impersonate.groups` instead.

## What the dev user can do

In `checkout`, `billing` and `legacy`: get, list, watch, create, update and patch on `syncedsecrets` and `secretsources`, and get, list and patch on Deployments, StatefulSets and DaemonSets. There is no rule for Secrets, so the user cannot read a value and neither can the server on their behalf. Try it:

```sh
kubectl --context k3d-rotaseer-e2e auth can-i get secrets --as dev@rotaseer.local -n checkout   # no
kubectl --context k3d-rotaseer-e2e auth can-i patch syncedsecrets.rotaseer.io --as dev@rotaseer.local -n checkout   # yes
```

## Undo it

```sh
scripts/dev-actions.sh down
```

This runs `helm upgrade` with `server.actions.enabled=false`, then deletes only the namespace `dex`, the `rotaseer-dev-actions` Roles and RoleBindings, the `coredns-custom` ConfigMap, the `rotaseer-dashboard` Secret and the pid files it wrote. It stops only the port-forwards it started, and starts the 8080 forward again for the read only dashboard. The cluster and all other namespaces stay. The `.dev-actions/` keys stay too, so the next `up` reuses them. Delete the folder to start with new keys.

## Check it by hand

```sh
curl -s http://127.0.0.1:8080/api/v1/me          # {"actions":true,"signedIn":false}
```

After signing in, the same call returns the user and a CSRF token. A change is a `POST /api/v1/actions` with the header `X-Rotaseer-Csrf`. Send `"dryRun": true` first.

## Troubleshooting

- Sign in fails with a name lookup error in the server log: wait a minute for CoreDNS to load the rewrite, or run `kubectl --context k3d-rotaseer-e2e -n kube-system rollout restart deployment/coredns`.
- The browser cannot open `dex.rotaseer.localhost:5556`: the 5556 forward is not running. Run `up` again.
- Port 8080 shows the old state after a server rollout: the forward lost its pod. Stop it and run `up`.
