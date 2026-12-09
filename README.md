# Platform Mesh search provider

Search Platform Mesh resources with OpenFGA permission filtering. Install the operator, search service, and the [kcp setup chart](examples/search-provider).

Requires a running Platform Mesh with OpenFGA, an OpenSearch backend, and the provider workspace `root:providers:search`. For portal access, use the existing `k8sapi-gateway` with DNS/TLS for organization hosts.

## 1. Copy and configure

Prepare the workspace kubeconfigs using [kubeconfig types and retrieval](docs/installation.md#kubeconfig-types-and-retrieval). The `*-admin.kubeconfig` files below access kcp workspaces; the commands that install pods use the hosting Kubernetes cluster's kubeconfig.

~~~sh
cp -R examples/search-provider ./my-search
kubectl --kubeconfig core-provider-admin.kubeconfig get apiexport core.platform-mesh.io \
  -o jsonpath='{.status.identityHash}'
~~~

Edit the copied values:

| File | Values to change |
| --- | --- |
| [values.yaml](examples/search-provider/values.yaml) | `coreIdentityHash` from the command above; `additionalPermissionClaims` for extra resource types. |
| [operator-values.yaml](examples/search-provider/operator-values.yaml) | `image.tag`, `opensearch.*`, and `searchableResources` (`group/version/Kind`). |
| [service-values.yaml](examples/search-provider/service-values.yaml) | Matching `image.tag`, `opensearch.*`, `openfga.grpcAddr`, `search.baseDomain`, and `searchIndex.tokenReviewWorkspacePath`. |

The example searches Accounts and AccountInfo. Use application images matching the included schemas, and keep `searchIndex.resource: searchindices`.

## 2. Apply the kcp setup

Register in the provider workspace, then bind in `root:orgs`:

~~~sh
helm template search ./my-search \
  | kubectl --kubeconfig search-provider-admin.kubeconfig apply -f -
helm template search ./my-search --set mode=binding \
  | kubectl --kubeconfig orgs-admin.kubeconfig apply -f -
~~~

Repeat the binding command for each organization and account workspace to search. Those workspaces also need their resource provider bindings. For new workspaces, use [default bindings](docs/installation.md#default-bindings).

## 3. Install the applications

Run against the hosting Kubernetes cluster. Both application kubeconfigs must target `root:providers:search` and be reachable from the pods. The OpenSearch password Secret named in the values must already exist.

~~~sh
kubectl create namespace platform-mesh-system --dry-run=client -o yaml | kubectl apply -f -
kubectl -n platform-mesh-system create secret generic search-operator-kubeconfig \
  --from-file=kubeconfig=search-operator.kubeconfig
kubectl -n platform-mesh-system create secret generic search-service-kubeconfig \
  --from-file=kubeconfig=search-service.kubeconfig
helm dependency build charts/search-operator
helm dependency build charts/search-service
helm upgrade --install search-operator ./charts/search-operator \
  -n platform-mesh-system -f my-search/operator-values.yaml --wait
helm upgrade --install search-service ./charts/search-service \
  -n platform-mesh-system -f my-search/service-values.yaml --wait
~~~

Platform Mesh can also [generate the kubeconfig Secrets](docs/installation.md#generated-credentials).

## Verify

Create or update an Account in a bound workspace, then query with a token for a user who can read it:

~~~sh
kubectl --kubeconfig orgs-admin.kubeconfig get searchindices.search.platform-mesh.io
curl --fail-with-body -H "Authorization: Bearer $SEARCH_TOKEN" \
  'https://acme.portal.example.com/rest/v1/search?q=example&resource=accounts'
~~~

Use your organization host. Its first label, JWT identity, and OpenFGA store must match your Platform Mesh IAM setup.

See [configuration examples](docs/installation.md) for extra resource types, credentials, and troubleshooting, or the [search API guide](search-service/README.md) for queries.
