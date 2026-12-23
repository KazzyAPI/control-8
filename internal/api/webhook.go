package api

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/KazzyAPI/control-8/internal/audit"
	"github.com/KazzyAPI/control-8/internal/background"
	"github.com/KazzyAPI/control-8/internal/outbound"
	"github.com/KazzyAPI/control-8/internal/redact"
	"github.com/KazzyAPI/control-8/internal/store"
)

const webhookTimeout = 5 * time.Second

// webhookBackoff are the waits between the three attempts (GRT-041).
var webhookBackoff = []time.Duration{time.Second, 5 * time.Second}

// notice is the body of a webhook call. One of the objects is set (GRT-040, MEM-012, AUTH-014).
type notice struct {
	Event         string         `json:"event"`
	At            string         `json:"at"`
	Grant         *Grant         `json:"grant,omitempty"`
	AccessRequest *requestNotice `json:"access_request,omitempty"`
	SignIn        *signInNotice  `json:"sign_in,omitempty"`
}

// requestNotice is an access request with the people who can decide it.
type requestNotice struct {
	AccessRequest
	OwnerEmails   []string `json:"owner_emails"`
	ApproverGroup *string  `json:"approver_group"`
}

type signInNotice struct {
	User string `json:"user"`
	IP   string `json:"ip"`
}

// subject says what the notice is about, for the audit entry of one that could not be delivered.
func (n notice) subject() audit.Event {
	e := audit.Event{Action: "webhook.failed", Outcome: audit.Failed, Details: audit.Details{Event: n.Event}}
	switch {
	case n.Grant != nil:
		e.Namespace, e.TargetType, e.TargetID = n.Grant.Namespace, "access_grant", n.Grant.ID
	case n.AccessRequest != nil:
		e.TargetType, e.TargetID = "product_access_request", n.AccessRequest.ID
	}
	return e
}

// notify sends a signed notice in the background. It neither delays nor fails the request that caused it.
func (s *server) notify(n notice) {
	url, secret := s.cfg.WebhookURL, s.cfg.WebhookSecret
	if url == "" {
		return
	}
	n.At = store.Ts(s.now())
	body, err := json.Marshal(n)
	if err != nil {
		s.log.Error("webhook", "event", n.Event, "err", err)
		return
	}
	body = redact.JSON(body)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	signature := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	s.wg.Go(func() {
		background.Guard("webhook", func() {
			for i := 0; ; i++ {
				err := post(url, signature, body)
				if err == nil {
					return
				}
				if i == len(s.hookBackoff) {
					s.log.Warn("webhook not delivered", "event", n.Event, "err", redact.Text(err.Error()))
					s.system(n.subject())
					return
				}
				time.Sleep(s.hookBackoff[i])
			}
		})
	})
}

func post(url, signature string, body []byte) error {
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-C8-Signature", signature)
	resp, err := outbound.Client(webhookTimeout).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("the receiver answered HTTP %d", resp.StatusCode)
	}
	return nil
}
