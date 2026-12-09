# Installation configuration examples

Follow the [README](../README.md) to install. These examples cover optional setup and customization.

## Kubeconfig types and retrieval

There are three kinds of kubeconfig in this setup:

| Kind | Used for | Where it comes from |
| --- | --- | --- |
| Hosting-cluster kubeconfig | Installing application pods, reading Secrets, and port-forwarding OpenSearch or OpenFGA. | Your Kubernetes cluster administrator or hosting platform. |
| kcp administrator kubeconfig | Registering APIExports and schemas, creating bindings, and granting workspace RBAC. | Your kcp installation or administrator. Its server points to the kcp frontproxy, with a `/clusters/<workspace>` path. |
| Application kubeconfigs | The operator and service connecting to kcp. | Secrets created by Platform Mesh `extraProviderConnections`, as shown below. They are not hosting-cluster ServiceAccount credentials. |

Start with the kcp administrator kubeconfig supplied by your installation. Create separate copies for the README's setup commands, keeping the original unchanged:

~~~sh
KCP_ADMIN_KUBECONFIG=/path/to/kcp-admin.kubeconfig
KCP_BASE_URL=https://kcp.example.com
CORE_PROVIDER_WORKSPACE=root:platform-mesh-system

for entry in "core-provider-admin:$CORE_PROVIDER_WORKSPACE" \
             "search-provider-admin:root:providers:search" \
             "orgs-admin:root:orgs" "acme-admin:root:orgs:acme"; do
  file="${entry%%:*}.kubeconfig"
  workspace="${entry#*:}"
  (umask 077; kubectl --kubeconfig "$KCP_ADMIN_KUBECONFIG" config view \
    --raw --minify --flatten > "$file")
  cluster=$(kubectl --kubeconfig "$file" config view --minify \
    -o jsonpath='{.contexts[0].context.cluster}')
  kubectl --kubeconfig "$file" config set-cluster "$cluster" \
    --server="$KCP_BASE_URL/clusters/$workspace"
done
~~~

Set `CORE_PROVIDER_WORKSPACE` to the workspace exporting `core.platform-mesh.io` in your installation, and replace `acme` with your organization. These copies retain administrator credentials: protect them and use them only for setup.

For the application kubeconfigs, first configure [generated credentials](#generated-credentials). Then retrieve the files using the hosting-cluster kubeconfig:

~~~sh
HOSTING_KUBECONFIG=/path/to/hosting-cluster.kubeconfig
for app in search-operator search-service; do
  (umask 077; kubectl --kubeconfig "$HOSTING_KUBECONFIG" -n platform-mesh-system \
    get secret "$app-kubeconfig" -o jsonpath='{.data.kubeconfig}' \
    | base64 --decode > "$app.kubeconfig")
done
~~~

The example connections use `external: false`, so their server addresses are reachable from application pods. For local service execution, request a separate connection with `external: true` and a different Secret name, or use a port-forward and adjust a local copy's endpoint and TLS server name. Do not replace the in-cluster application's kubeconfig with a localhost endpoint.

## Generated credentials

Add to your existing `PlatformMesh` resource to generate the two kubeconfig Secrets. Create `root:providers:search` through your workspace provisioning first.

~~~yaml
spec:
  kcp:
    extraProviderConnections:
      - path: root:providers:search
        secret: search-operator-kubeconfig
        namespace: platform-mesh-system
        external: false
        adminAuth: true
      - path: root:providers:search
        secret: search-service-kubeconfig
        namespace: platform-mesh-system
        external: false
        adminAuth: true
~~~

These connections use administrator credentials and need no additional RBAC. For scoped credentials, use separate identities for the operator and service and grant access in kcp as shown below. A RoleBinding in the hosting Kubernetes cluster does not grant access to kcp.

### Scoped operator permissions

Apply the following example in each kcp workspace the operator reads or writes, using that workspace's administrator kubeconfig. Replace the subject with the username authenticated by the operator's kcp credential. This example covers Accounts and AccountInfo; add the groups and resources from `searchableResources` for other resource types.

~~~yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: search-operator
rules:
  - apiGroups: [apis.kcp.io]
    resources: [apibindings, apiexports, apiexportendpointslices, apiresourceschemas]
    verbs: [get, list, watch]
  - apiGroups: [core.kcp.io]
    resources: [logicalclusters]
    verbs: [get, list, watch]
  - apiGroups: [tenancy.kcp.io]
    resources: [workspaces]
    verbs: [get, list, watch]
  - apiGroups: [core.platform-mesh.io]
    resources: [accounts, accountinfos]
    verbs: [get, list, watch, patch, update]
  - apiGroups: [core.platform-mesh.io]
    resources: [accounts/status, accountinfos/status]
    verbs: [get, patch, update]
  - apiGroups: [search.platform-mesh.io]
    resources: [searchconfigs]
    verbs: [get, list, watch]
  - apiGroups: [search.platform-mesh.io]
    resources: [searchindices]
    verbs: [get, list, watch, create, patch, update, delete]
  - apiGroups: [search.platform-mesh.io]
    resources: [searchindices/status, searchindices/finalizers]
    verbs: [get, patch, update]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: search-operator
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: search-operator
subjects:
  - kind: User
    apiGroup: rbac.authorization.k8s.io
    name: REPLACE_WITH_OPERATOR_KCP_USERNAME
~~~

The provider workspace needs API/schema and SearchConfig reads. `root:orgs` needs workspace reads and SearchIndex writes. Organization and account workspaces need resource watches and the patch/update permissions used to maintain indexing finalizers and counts. kcp workspace access and accepted APIBinding permission claims are required in addition to these roles.

### Scoped service permissions

Apply this read role in `root:providers:search` and `root:orgs`, and grant TokenReview creation in `searchIndex.tokenReviewWorkspacePath`. Replace the subject with the service's kcp username. Remove the TokenReview rule from workspace copies where it is not needed.

~~~yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: search-service
rules:
  - apiGroups: [search.platform-mesh.io]
    resources: [searchindices]
    verbs: [get, list]
  - apiGroups: [tenancy.kcp.io]
    resources: [workspaces]
    verbs: [get]
  - apiGroups: [authentication.k8s.io]
    resources: [tokenreviews]
    verbs: [create]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: search-service
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: search-service
subjects:
  - kind: User
    apiGroup: rbac.authorization.k8s.io
    name: REPLACE_WITH_SERVICE_KCP_USERNAME
~~~

These permissions let the service validate caller tokens and resolve indices; result authorization still uses the caller's JWT identity and OpenFGA permissions. The service does not need SearchIndex write access.

## Default bindings

Add to each relevant organization/account `WorkspaceType`. Apply bindings separately to existing workspaces.

~~~yaml
spec:
  defaultAPIBindings:
    - path: root:providers:search
      export: search.platform-mesh.io
~~~

## Additional resource types

In `my-search/values.yaml`, add a claim using the owning provider's APIExport identity hash:

~~~yaml
coreIdentityHash: <core-export-identity-hash>
additionalPermissionClaims:
  - group: example.io
    resource: widgets
    identityHash: <widget-export-identity-hash>
~~~

In `my-search/operator-values.yaml`, add the matching GVK:

~~~yaml
searchableResources: "core.platform-mesh.io/v1alpha1/Account,core.platform-mesh.io/v1alpha1/AccountInfo,example.io/v1alpha1/Widget"
~~~

Reapply provider registration, consumer bindings, and the operator release using the README commands. The consumer must also bind the widget provider. The setup chart generates export claims and accepted binding claims using the kcp `v1alpha2` format.

## Searchable fields

Optional: bind the search API in the resource provider workspace, then apply a `SearchConfig` there. Use its full APIResourceSchema name and fields present in that schema:

~~~yaml
apiVersion: search.platform-mesh.io/v1alpha1
kind: SearchConfig
metadata:
  name: <api-resource-schema-name>
spec:
  apiResourceSchemaRef:
    name: <api-resource-schema-name>
  exactFields:
    - spec.tags
~~~

Without a SearchConfig, schema leaf fields are searchable. `exactFields` enables filtering. For `semanticFields`, first deploy an OpenSearch ML model and set `opensearch.semanticModelId` on the operator. `excludedFields` does not redact the stored resource payload.

## Troubleshooting

~~~sh
kubectl -n platform-mesh-system logs deployment/search-operator
kubectl -n platform-mesh-system logs deployment/search-service
kubectl -n platform-mesh-system get httproute search-service -o yaml
kubectl --kubeconfig search-provider-admin.kubeconfig get apiexportendpointslice search.platform-mesh.io -o yaml
kubectl --kubeconfig acme-admin.kubeconfig get apibinding search.platform-mesh.io -o yaml
~~~

| Problem | Check |
| --- | --- |
| Pods fail to start | Kubeconfig Secret key `kubeconfig`, kcp connectivity, endpoint slice endpoints, and OpenSearch URL/password/TLS. |
| No indices or documents | Bindings are `Bound`, claims are accepted, GVKs are configured, and AccountInfo exists. SearchIndex objects live in `root:orgs`; the resource plural is `searchindices`. |
| Authentication or empty results | Organization Host and Bearer header reach the service; TokenReview workspace accepts the JWT; OpenFGA store, user, account membership, and resource `get` permission match. |
| Route unavailable | DNS/TLS and HTTPRoute `Accepted`/`ResolvedRefs` conditions. The chart expects `k8sapi-gateway` in the application namespace. |

See the full [operator values](../charts/search-operator/values.yaml), [service values](../charts/search-service/values.yaml), and [authorization design](../adr/002-search-authorization.md) for other options.
