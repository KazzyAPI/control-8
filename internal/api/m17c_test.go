package api

import "testing"

// MEM-002, MEM-004, MEM-005, MEM-006, MEM-007, MEM-009, MEM-010.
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

	dir := p.must(200, "GET", "/api/v1/products/pay", "", outsider)
	if dir["member"] != false || dir["counts"] != nil || dir["approver_group"] != nil {
		t.Fatalf("directory entry %v", dir)
	}
	if w := p.do("GET", "/api/v1/products/pay/applications", "", outsider); w.Code != 404 {
		t.Fatalf("non-member applications = %d", w.Code)
	}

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

	// MEM-010: a non-member cannot request elevated access.
	if w := p.do("POST", "/api/v1/access-grants", `{"target":"home","namespace":"b","product":"shop","reason":"need a prod window today","duration_minutes":30}`, outsider); w.Code != 403 || jm(w)["code"] != "not_a_member" {
		t.Fatalf("non-member grant = %d %s", w.Code, w.Body)
	}

	// GRT-030: a member with no active grant is refused before a deployment row exists.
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
