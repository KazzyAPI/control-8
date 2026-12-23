package api

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KazzyAPI/control-8/internal/auth"
	"github.com/KazzyAPI/control-8/internal/store"
)

// token gives an existing user an API token and returns its header.
func (e *env) token(sub, role string) map[string]string {
	plain, hash := auth.GenToken()
	if _, err := e.s.db.Exec(`INSERT INTO token(id,name,hash,owner_sub,role,expires_at) VALUES(?,?,?,?,?,?)`,
		auth.NewID("tok"), "t-"+sub, hash, sub, role, store.Ts(time.Now().Add(time.Hour))); err != nil {
		e.t.Fatal(err)
	}
	return map[string]string{"Authorization": "Bearer " + plain}
}

// DOM-004, D-153: one person cannot file with their API token and approve with their session.
func TestDOM004_TokenOwnerCannotApproveOwnRequest(t *testing.T) {
	m := newM8(t)
	m.grant(m.aa, "30")
	var sub string
	m.s.db.QueryRow(`SELECT subject FROM "user" WHERE id=?`, m.uid(m.aa)).Scan(&sub)
	c, b := m.prodDeploy(m.token(sub, "admin"), "1")
	if c != 202 {
		t.Fatalf("request with token = %d %s", c, b)
	}
	var d map[string]any
	json.Unmarshal([]byte(b), &d)
	if w := m.do("POST", "/api/v1/deployments/"+d["id"].(string)+"/approve", "", m.aa); w.Code != 403 || !strings.Contains(w.Body.String(), "self_approval") {
		t.Fatalf("the token's owner approved their own request: %d %s", w.Code, w.Body)
	}
}

func (e *env) uid(h map[string]string) string {
	var me map[string]any
	json.Unmarshal(e.do("GET", "/api/v1/me", "", h).Body.Bytes(), &me)
	return me["id"].(string)
}

// AUTH-013: parallel guesses cannot outrun the failure counter.
func TestAUTH013_ParallelGuessesAreCounted(t *testing.T) {
	e := newEnv(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	tried := 0
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if e.do("POST", "/auth/break-glass", `{"password":"x"}`, nil).Code == 401 {
				mu.Lock()
				tried++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if tried > 5 {
		t.Fatalf("%d passwords were checked, the limit is 5", tried)
	}
}

// AUTH-043: the revision event reaches every viewer, so it must not carry the manifest text.
func TestAUTH043_RevisionEventHasNoManifest(t *testing.T) {
	m := newM8(t)
	sub, _, _ := m.s.bus.Subscribe(nil)
	m.revision(cm)
	for {
		select {
		case ev := <-sub.C:
			if ev.Type != "revision.created" {
				continue
			}
			if b, _ := json.Marshal(ev.Data); strings.Contains(string(b), "manifests_input") {
				t.Fatalf("event carries the manifest: %s", b)
			}
			return
		default:
			t.Fatal("no revision.created event")
		}
	}
}
