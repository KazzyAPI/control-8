package api

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/KazzyAPI/control-8/internal/auth"
	"github.com/KazzyAPI/control-8/internal/events"
)

// MEM-002, MEM-004, MEM-005, MEM-006, MEM-007, MEM-009, MEM-010.
// To somebody outside, a real product and an invented one look the same everywhere a name can be tried (D-166). A viewer may ask for
// more. Asking for elevated access takes an operator: a viewer is told so, an outsider is told nothing (MEM-010). A member without an
// active grant is refused before a deployment row exists (GRT-030).
func TestM17c_MembershipOwnersAndRequests(t *testing.T) {
	p := newPRD(t)
	p.s.cfg.ProductCreatorGroup = "makers"
	maker := p.user("maker", `["makers"]`)
	outsider := p.user("outsider", `[]`)

	p.must(201, "POST", "/api/v1/products", `{"slug":"pay","name":"Pay"}`, maker)
	me := p.must(200, "GET", "/api/v1/me", "", maker)
	owned, _ := me["owner_of"].([]any)
	if len(owned) != 1 || owned[0] != "pay" {
		t.Fatalf("owner_of = %v", me["owner_of"])
	}

	for _, c := range [][3]string{{"GET", "/api/v1/products/%s", ""}, {"GET", "/api/v1/products/%s/applications", ""}, {"PATCH", "/api/v1/products/%s", `{}`}, {"GET", "/api/v1/products/%s/members", ""},
		{"POST", "/api/v1/products/%s/access-requests", `{"reason":"need to ship the payments api"}`}, {"POST", "/api/v1/products/%s/owners", `{"user":"usr_outsider"}`},
		{"POST", "/api/v1/access-grants", `{"target":"home","namespace":"b","product":"%s","reason":"need a prod window today","duration_minutes":30}`}} {
		try := func(slug string) string {
			w := p.do(c[0], strings.ReplaceAll(c[1], "%s", slug), strings.ReplaceAll(c[2], "%s", slug), outsider)
			return strconv.Itoa(w.Code) + strings.ReplaceAll(w.Body.String(), slug, "X")
		}
		if real, made := try("pay"), try("nope"); real != made || real[0] != '4' {
			t.Errorf("%s %s: real %s, invented %s", c[0], c[1], real, made)
		}
	}
	p.bind("rb_out", "newcomers", "", "pay", "viewer")
	outsider = p.user("outsider2", `["newcomers"]`)

	req := p.must(201, "POST", "/api/v1/products/pay/access-requests", `{"reason":"need to ship the payments api"}`, outsider)
	id := req["id"].(string)
	if w := p.do("POST", "/api/v1/access-requests/"+id+"/approve", `{}`, outsider); w.Code != 403 {
		t.Fatalf("self-approve = %d %s", w.Code, w.Body)
	}
	p.must(200, "POST", "/api/v1/access-requests/"+id+"/approve", `{"granted_role":"operator"}`, maker)
	if got := p.must(200, "GET", "/api/v1/products/pay", "", outsider); got["member"] != true || got["my_role"] != "operator" {
		t.Fatalf("after approve %v", got)
	}

	if w := p.do("DELETE", "/api/v1/products/pay/owners/usr_maker", "", maker); w.Code != 409 || jm(w)["code"] != "last_owner" {
		t.Fatalf("last owner = %d %s", w.Code, w.Body)
	}

	p.bind("rb_shopv", "shop-readers", "", "shop", "viewer")
	if w := p.do("POST", "/api/v1/access-grants", `{"target":"home","namespace":"b","product":"shop","reason":"need a prod window today","duration_minutes":30}`, outsider); jm(w)["code"] != "invalid_body" {
		t.Fatalf("non-member grant = %d %s", w.Code, w.Body)
	}
	if w := p.do("POST", "/api/v1/access-grants", `{"target":"home","namespace":"b","product":"shop","reason":"need a prod window today","duration_minutes":30}`, p.user("reader", `["shop-readers"]`)); w.Code != 403 || jm(w)["code"] != "not_a_member" {
		t.Fatalf("viewer grant = %d %s", w.Code, w.Body)
	}

	before := p.audits("deployment.request", "denied")
	body := `{"revision":1,"confirm_safety_profile":"as_is","confirm_environment_tier":"prod","reason":"ship"}`
	if w := p.do("POST", "/api/v1/namespaces/b/stacks/api/deployments", body, p.sop); w.Code != 403 || jm(w)["code"] != "grant_required" {
		t.Fatalf("front door = %d %s", w.Code, w.Body)
	}
	var rows int
	p.s.db.QueryRow(`SELECT count(*) FROM deployment`).Scan(&rows)
	if rows != 0 || p.audits("deployment.request", "denied") != before+1 {
		t.Fatalf("deployments=%d denied audits %d -> %d", rows, before, p.audits("deployment.request", "denied"))
	}
}

// setup17c adds the product pay without an approver group. Its only owner is maker, and it has a prod environment.
func (p *prd) setup17c() (maker, bob, carol, ga map[string]string) {
	p.s.cfg.ProductCreatorGroup = "makers"
	maker, bob, carol, ga = p.user("maker", `["makers"]`), p.user("bob", `[]`), p.user("carol", `[]`), p.user("ga", `["gadm"]`)
	p.bind("rb_ga", "gadm", "", "", "global_admin")
	p.must(201, "POST", "/api/v1/products", `{"slug":"pay","name":"Pay"}`, maker)
	p.must(201, "POST", "/api/v1/products/pay/environments", `{"name":"prod","tier":"prod","target":"home","namespace":"p","confirm_prod":"pay"}`, ga)
	return
}

const eaBody = `{"target":"home","namespace":"p","product":"pay","reason":"hotfix for payments api","duration_minutes":30}`

// MEM-008, MEM-007, MEM-006, AUTH-027: sole owner without a group needs the global_admin fallback; a second owner then approves.
// With a second owner the first can go (MEM-006), and either of them approves. Removing a member revokes their active grants (MEM-013).
func TestM17c_FallbackAndLastOwner(t *testing.T) {
	p := newPRD(t)
	maker, bob, carol, ga := p.setup17c()
	g := p.must(201, "POST", "/api/v1/access-grants", eaBody, maker)
	if g["fallback_required"] != true {
		t.Fatalf("fallback_required = %v", g["fallback_required"])
	}
	id := g["id"].(string)
	p.must(200, "PUT", "/api/v1/products/pay/members/usr_bob", `{"role":"operator"}`, maker)
	if w := p.do("POST", "/api/v1/access-grants/"+id+"/approve", `{}`, bob); w.Code != 403 {
		t.Fatalf("another member approved a fallback grant: %d", w.Code)
	}
	if w := p.do("POST", "/api/v1/access-grants/"+id+"/approve", `{}`, maker); w.Code != 403 || jm(w)["code"] != "self_approval" {
		t.Fatalf("self approve = %d %s", w.Code, w.Body)
	}
	p.must(200, "POST", "/api/v1/access-grants/"+id+"/approve", `{}`, ga)
	if p.audits("access_grant.approve_as_fallback", "success") != 1 {
		t.Fatal("approved_as_fallback not audited")
	}
	p.must(201, "POST", "/api/v1/products/pay/owners", `{"user":"usr_carol"}`, ga)
	bg := p.must(201, "POST", "/api/v1/access-grants", eaBody, bob)
	if bg["fallback_required"] != false {
		t.Fatalf("fallback with two owners: %v", bg["fallback_required"])
	}
	p.must(200, "POST", "/api/v1/access-grants/"+bg["id"].(string)+"/approve", `{}`, carol)
	if w := p.do("DELETE", "/api/v1/products/pay/owners/usr_maker", "", ga); w.Code != 204 {
		t.Fatalf("remove first owner = %d", w.Code)
	}
	if w := p.do("DELETE", "/api/v1/products/pay/owners/usr_carol", "", ga); w.Code != 409 || jm(w)["code"] != "last_owner" {
		t.Fatalf("last owner = %d %s", w.Code, w.Body)
	}
	p.must(200, "PUT", "/api/v1/products/pay/members/usr_bob", `{"role":"operator"}`, carol)
	if w := p.do("DELETE", "/api/v1/products/pay/members/usr_bob", "", carol); w.Code != 204 {
		t.Fatalf("remove member = %d", w.Code)
	}
	if got := p.must(200, "GET", "/api/v1/access-grants/"+bg["id"].(string), "", ga); got["status"] != "revoked" || got["revoke_reason"] != "membership_removed" {
		t.Fatalf("grant after removal %v", got)
	}
}

// MEM-007: owners OR approver_group approve; a user in neither is refused.
// Owners may set the group (MEM-004).
func TestM17c_ApproverORLogic(t *testing.T) {
	p := newPRD(t)
	maker, _, _, ga := p.setup17c()
	p.must(200, "PATCH", "/api/v1/products/pay", `{"approver_group":"pay-apr"}`, maker)
	grp, other, req := p.user("grp", `["pay-apr"]`), p.user("other", `[]`), p.user("req", `["readers"]`)
	p.bind("rb_req", "readers", "", "pay", "viewer")
	p.must(201, "POST", "/api/v1/products/pay/access-requests", `{"reason":"need to change payments"}`, req)
	id := p.must(200, "GET", "/api/v1/access-requests/mine", "", req)["items"].([]any)[0].(map[string]any)["id"].(string)
	if w := p.do("POST", "/api/v1/access-requests/"+id+"/approve", `{}`, other); w.Code != 403 {
		t.Fatalf("outsider approved: %d", w.Code)
	}
	if w := p.do("POST", "/api/v1/access-requests/"+id+"/approve", `{}`, ga); w.Code != 403 {
		t.Fatalf("global_admin approved outside fallback: %d", w.Code)
	}
	p.must(200, "POST", "/api/v1/access-requests/"+id+"/approve", `{"granted_role":"operator"}`, grp)
	if got := p.must(200, "GET", "/api/v1/products/pay", "", req); got["my_role"] != "operator" {
		t.Fatalf("granted role %v", got["my_role"])
	}
}

// AUTH-028, MEM-003: product operator deploys to non-prod with no namespace binding; viewer 403; non-member 403 not_a_member.
func TestAUTH028_NonProdMembershipIsEnough(t *testing.T) {
	p := newPRD(t)
	body := `{"revision":1,"confirm_safety_profile":"as_is","confirm_environment_tier":"non-prod","reason":"x"}`
	url := "/api/v1/namespaces/a/stacks/api/deployments"
	p.bind("rb_nsop", "nsop", "a", "", "operator")
	nsop, viewer := p.user("nsop", `["nsop"]`), p.user("shopviewer", `[]`)
	p.must(201, "POST", "/api/v1/role-bindings", `{"user":"usr_shopviewer","product":"shop","role":"viewer"}`, p.admin)
	if w := p.do("POST", url, body, nsop); w.Code != 403 || jm(w)["code"] != "not_a_member" {
		t.Fatalf("namespace operator non-member = %d %s", w.Code, w.Body)
	}
	if p.do("GET", "/api/v1/namespaces/a/stacks/api", "", nsop).Code != 200 {
		t.Fatal("namespace operator must still view the stack")
	}
	if w := p.do("POST", url, body, viewer); w.Code != 403 {
		t.Fatalf("product viewer = %d", w.Code)
	}
	if w := p.do("POST", url, body, p.sop); w.Code != 202 {
		t.Fatalf("product operator = %d %s", w.Code, w.Body)
	}
	p.s.wg.Wait()
}

// GRT-030, D-141: prod-tier deploy needs an ACTIVE grant; an approved grant with a future start is refused,
// before any deployment row, with exactly one denied audit event and the approvers in the body.
// The check of the worker follows the same rule (GRT-031).
func TestGRT030_FrontDoorRefusesFutureStart(t *testing.T) {
	p := newPRD(t)
	start := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	g := p.must(201, "POST", "/api/v1/access-grants", `{"target":"home","namespace":"b","product":"shop","reason":"staging release window","duration_minutes":30,"starts_at":"`+start+`"}`, p.sop)
	if got := p.must(200, "POST", "/api/v1/access-grants/"+g["id"].(string)+"/approve", `{}`, p.sapr); got["status"] != "approved" {
		t.Fatalf("status %v", got["status"])
	}
	body := `{"revision":1,"confirm_safety_profile":"as_is","confirm_environment_tier":"prod","reason":"ship"}`
	w := p.do("POST", "/api/v1/namespaces/b/stacks/api/deployments", body, p.sop)
	m := jm(w)
	if w.Code != 403 || m["code"] != "grant_required" || m["request_url"] != "/access/request?namespace=b&target=home" || m["approvers"] == nil || m["pending_grant"] == nil {
		t.Fatalf("front door = %d %s", w.Code, w.Body)
	}
	var rows int
	p.s.db.QueryRow(`SELECT count(*) FROM deployment`).Scan(&rows)
	if rows != 0 || p.audits("deployment.request", "denied") != 1 {
		t.Fatalf("rows=%d denied=%d", rows, p.audits("deployment.request", "denied"))
	}
	id := g["id"].(string)
	if why, err := p.s.stillAllowed(Deployment{GrantID: &id}, p.stack("b", "api")); err != nil || why != "grant_expired" {
		t.Fatalf("worker accepted a future-start grant: %q %v", why, err)
	}
}

// MEM-011, EVT: access-request events reach the requester, owners and global_admin, never a non-member.
func TestM17c_RequestEventAudience(t *testing.T) {
	p := newPRD(t)
	maker, _, _, _ := p.setup17c()
	_ = maker
	var pid string
	p.s.db.QueryRow(`SELECT id FROM product WHERE slug='pay'`).Scan(&pid)
	ev := events.Event{Type: "product_access_request.updated", Product: pid, Requester: "usr_req"}
	who := map[string]*auth.Principal{
		"owner": {ID: "usr_maker", UserID: "usr_maker"}, "requester": {ID: "usr_req", UserID: "usr_req"},
		"outsider": {ID: "usr_x", UserID: "usr_x", Groups: []string{"nothing"}}, "ga": {ID: "usr_ga", UserID: "usr_ga", Groups: []string{"gadm"}}}
	for name, want := range map[string]bool{"owner": true, "requester": true, "outsider": false, "ga": true} {
		if got := p.s.visible(who[name], ev); got != want {
			t.Errorf("%s visible = %v", name, got)
		}
	}
}
