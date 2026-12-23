package api

import (
	"maps"
	"net/http"
	"slices"

	"github.com/KazzyAPI/control-8/internal/authz"
)

// routes registers the whole API and returns its patterns, which a test compares with the contract (API-002).
func (s *server) routes(mux *http.ServeMux) []string {
	const (
		namespace   = "/api/v1/namespaces/{ns}"
		stack       = namespace + "/stacks/{stack}"
		product     = "/api/v1/products/{product}"
		application = product + "/applications/{app}"
		release     = application + "/environments/{env}/release"
		request     = "/api/v1/access-requests/{id}"
		grant       = "/api/v1/access-grants/{id}"
		deployment  = "/api/v1/deployments/{id}"
	)
	all := map[string]http.HandlerFunc{
		"POST /auth/break-glass": s.breakGlass,
		"GET /auth/login":        s.companyLogin,
		"GET " + callbackPath:    s.companyCallback,
		"GET /api/v1/sign-in":    s.signInOptions,
		"GET " + release:         s.releaseRoute(authz.Viewer, "release.get", s.getRelease),
		"PUT " + release:         s.releaseRoute(authz.Operator, "release.request", s.putRelease),
	}
	signedIn := map[string]handler{
		"POST /auth/logout":                 s.logout,
		"GET /api/v1/me":                    s.me,
		"GET /api/v1/events":                s.stream,
		"GET /api/v1/tokens":                s.listTokens,
		"GET /api/v1/role-bindings":         s.listBindings,
		"POST /api/v1/role-bindings":        s.createBinding,
		"DELETE /api/v1/role-bindings/{id}": s.deleteBinding,
		"GET /api/v1/users":                 s.searchUsers,
		"GET /api/v1/audit":                 s.queryAudit,
		"GET /api/v1/targets":               s.listTargets,
		"GET /api/v1/targets/{target}":      s.getTarget,
		"GET /api/v1/gitops":                s.getGit,
		"GET /api/v1/inventory":             s.inventory,
		"GET /api/v1/policies/global":       s.getGlobalPolicy,
		"PUT /api/v1/policies/global":       s.putGlobalPolicy,

		"GET /api/v1/namespaces":                  s.listNamespaces,
		"POST /api/v1/namespaces":                 s.createNamespace,
		"GET " + namespace:                        s.getNamespace,
		"PATCH " + namespace:                      s.updateNamespace,
		"DELETE " + namespace:                     s.deleteNamespace,
		"GET " + namespace + "/policy":            s.getNamespacePolicy,
		"PUT " + namespace + "/policy":            s.putNamespacePolicy,
		"GET " + namespace + "/policy/effective":  s.getEffectivePolicy,
		"GET " + namespace + "/assets":            s.listAssets,
		"POST " + namespace + "/assets":           s.createAsset,
		"GET " + namespace + "/assets/{asset}":    s.getAsset,
		"PATCH " + namespace + "/assets/{asset}":  s.updateAsset,
		"DELETE " + namespace + "/assets/{asset}": s.deleteAsset,

		"GET " + namespace + "/stacks":         s.listStacks,
		"POST " + namespace + "/stacks":        s.createStack,
		"GET " + stack:                         s.getStack,
		"DELETE " + stack:                      s.deleteStack,
		"GET " + stack + "/services":           s.listServices,
		"GET " + stack + "/revisions":          s.listRevisions,
		"POST " + stack + "/revisions":         s.createRevision,
		"GET " + stack + "/revisions/{n}":      s.getRevision,
		"GET " + stack + "/revisions/{n}/diff": s.diffRevision,
		"GET " + stack + "/deployments":        s.listDeployments,
		"POST " + stack + "/deployments":       s.requestDeployment,
		"POST " + stack + "/image-updates":     s.requestImageUpdate,

		"GET /api/v1/deployments":         s.currentDeployments,
		"GET " + deployment:               s.getDeployment,
		"POST " + deployment + "/approve": s.approveDeployment,
		"POST " + deployment + "/reject":  s.rejectDeployment,
		"POST " + deployment + "/cancel":  s.cancelDeployment,

		"GET /api/v1/access-grants":      s.listGrants,
		"POST /api/v1/access-grants":     s.requestGrant,
		"GET /api/v1/access-grants/mine": s.myGrants,
		"GET " + grant:                   s.getGrant,
		"POST " + grant + "/approve":     s.approveGrant,
		"POST " + grant + "/deny":        s.denyGrant,
		"POST " + grant + "/revoke":      s.revokeGrant,

		"GET /api/v1/products":                      s.listProducts,
		"POST /api/v1/products":                     s.createProduct,
		"GET " + product:                            s.getProduct,
		"PATCH " + product:                          s.updateProduct,
		"DELETE " + product:                         s.deleteProduct,
		"GET " + product + "/overview":              s.productOverview,
		"GET " + product + "/applications":          s.listApplications,
		"POST " + product + "/applications":         s.createApplication,
		"GET " + application:                        s.getApplication,
		"PATCH " + application:                      s.updateApplication,
		"DELETE " + application:                     s.deleteApplication,
		"POST " + application + "/stacks":           s.placeApplication,
		"POST " + application + "/promote":          s.promoteApplication,
		"GET " + product + "/environments":          s.listEnvironments,
		"POST " + product + "/environments":         s.createEnvironment,
		"GET " + product + "/environments/{env}":    s.getEnvironment,
		"PATCH " + product + "/environments/{env}":  s.updateEnvironment,
		"DELETE " + product + "/environments/{env}": s.deleteEnvironment,

		"GET " + product + "/members":           s.listMembers,
		"PUT " + product + "/members/{user}":    s.setMember,
		"DELETE " + product + "/members/{user}": s.removeMember,
		"GET " + product + "/owners":            s.listOwners,
		"POST " + product + "/owners":           s.addOwner,
		"DELETE " + product + "/owners/{user}":  s.removeOwner,
		"GET " + product + "/access-requests":   s.listProductRequests,
		"POST " + product + "/access-requests":  s.requestAccess,
		"GET /api/v1/access-requests/mine":      s.myRequests,
		"POST " + request + "/approve":          s.approveRequest,
		"POST " + request + "/deny":             s.denyRequest,
		"POST " + request + "/cancel":           s.cancelRequest,
	}
	for pattern, h := range signedIn {
		all[pattern] = s.api(h)
	}
	for pattern, h := range all {
		mux.HandleFunc(pattern, h)
	}
	mux.HandleFunc("/api/v1/", func(w http.ResponseWriter, r *http.Request) { s.fail(w, r, caller{}, noSuch("route")) })
	return slices.Sorted(maps.Keys(all))
}
