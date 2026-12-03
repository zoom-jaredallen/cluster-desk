# Browser authentication with Dex and K3s

This profile uses one OIDC issuer and one ID-token audience accepted by both Cluster Desk and Kubernetes. The browser receives a secure, HTTP-only session cookie. Cluster Desk holds the ID token in memory and presents it to Kubernetes on each authorized read. The Kubernetes API applies the user's RBAC grants. Use one application replica for this session model.

## Configure the issuer and cluster

1. Register the confidential client `cluster-desk` with the exact redirect URI `https://desk.example.org/auth/callback`. Enable the authorization code flow, S256 PKCE and the `openid`, `profile` and `email` scopes. The example uses a verified email claim and maps it to the Kubernetes username `desk:reader@example.org`. Restrict the issuer to trusted email domains and manage changes to addresses used in role bindings.
2. Replace the example hostnames in the supplied files. The browser, application and K3s servers must all reach the same HTTPS issuer URL and trust its certificate. These chart values assume the application image already trusts the issuer's signing CA for TLS.
3. Merge the API server arguments into the existing K3s configuration on each server. Install the issuer's TLS CA bundle at the indicated path or omit the CA argument when the operating system already trusts the issuer. Follow the cluster's rolling restart procedure. The sample uses the API server's flag-based OIDC configuration. Clusters using a structured authentication configuration can express the equivalent issuer, audience, claim and username prefix there. [K3s example](../examples/oidc/k3s.yaml) · [Kubernetes authentication](https://kubernetes.io/docs/reference/access-authn-authz/authentication/) · [Dex integration](https://dexidp.io/docs/guides/kubernetes/)
4. Review the sample Role and RoleBinding, replace the test identity and apply them in an existing target namespace. They grant permission to list workloads in one namespace. The dashboard will show only the resources the caller can read. [Reader permissions](../examples/oidc/reader.yaml)
5. In the Cluster Desk namespace, provision the serving TLS Secret `cluster-desk-tls` and a Secret named `cluster-desk-oidc` with the key `CLUSTERDESK_OIDC_CLIENT_SECRET` using the installation's secret manager. Add the supplied values to the Helm installation alongside the selected image settings. Serve the public HTTPS origin with the same host and port as the registered callback. [Chart values](../examples/oidc/values.yaml)

The chart denies ingress by default. Set `networkPolicy.allowedPeers` to the intended ingress controller namespace and pod selectors when routing through a controller. Configure that route for HTTPS to the service when using the TLS sample.

Open the dashboard, select **Sign in**, choose the authorized namespace and open Workloads. Check that an ungranted namespace is denied. Select **Sign out** to end the Cluster Desk session. The issuer controls its own single sign-on session.

## Repeat the isolated browser test

Run on a Docker host with Bash, Python 3, OpenSSL, `htpasswd`, curl, Node.js and Chrome. Build the application image and install the web test dependencies first.

```sh
docker build -t cluster-desk:local .
npm ci --prefix web
CHROME_BIN=/usr/bin/google-chrome scripts/e2e/oidc.sh
```

Set `DESK_IMAGE` to exercise another locally available build. On macOS set `CHROME_BIN` to the Chrome executable inside the application bundle.

The script creates disposable Dex and agentless K3s containers sharing a loopback-accessible test environment. It generates temporary credentials and pins the test certificate in Chromium. The test signs in, verifies an allowed workload through the REST API and UI, checks HTTP 403 in a second namespace, signs out and checks HTTP 401 on the previously allowed resource. All kubectl operations run inside the disposable API container. The script removes its containers, volumes and credentials on exit.
