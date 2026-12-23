package api

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/KazzyAPI/control-8/internal/digest"
	"github.com/KazzyAPI/control-8/internal/image"
	"github.com/KazzyAPI/control-8/internal/policy"
	"github.com/KazzyAPI/control-8/internal/redact"
	rt "github.com/KazzyAPI/control-8/internal/runtime"
	k8s "github.com/KazzyAPI/control-8/internal/runtime/kubernetes"
	"github.com/KazzyAPI/control-8/internal/scan"
	"github.com/KazzyAPI/control-8/internal/store"
)

// The states of a release check.
const (
	passed    = "passed"
	broken    = "failed"
	exception = "exception"
	skipped   = "skipped"
)

// WithScanner makes every prod apply depend on a scan of its exact images (D-159). resolve turns repo:tag into a digest.
func WithScanner(c *scan.Client, resolve digest.Resolver) Option {
	return func(s *server) { s.scanner, s.resolve = c, resolve }
}

// automatic reports whether a prod stack releases on checks alone (D-158). A profile without automatic rollback keeps the grant and the
// approver.
func (x Stack) automatic(profile string) bool {
	return x.Tier == prod && x.Mode == automatic && profile == managedRollout
}

// levelCheck refuses prod for an app from Git whose app.yaml does not say accessLevel: prod (D-168). It comes on top of the grant or the
// automatic checks, and break-glass does not skip it. It looks at the app, not the stack, so taking an environment out of the file is no
// way around it.
func (x Stack) levelCheck() error {
	if x.Tier != prod || x.GitRow.Path == nil || x.Promoted {
		return nil
	}
	return forbid("access_level", "This app is non-prod only. Set accessLevel: prod in "+*x.GitRow.Path+"/app.yaml and merge.")
}

// imagesOf lists the images of some objects, each once.
func imagesOf(objs []rt.Object) (out []string) {
	for _, o := range objs {
		for _, c := range k8s.Containers(o) {
			if ref := k8s.Str(c, "image"); !slices.Contains(out, ref) {
				out = append(out, ref)
			}
		}
	}
	return out
}

// runChecks are the prod release checks. They run when a release is requested and again when it starts, and any doubt blocks it. accept
// says whether the findings of one image are covered by an exception; nil means that none are. The checks that ran are returned in both
// cases.
func (s *server) runChecks(ctx context.Context, x Stack, v Revision, accept func(ScannedImage) bool) ([]Check, error) {
	if x.Tier != prod || s.scanner == nil && !x.automatic(v.Profile) {
		return nil, nil
	}
	checks := []Check{{Name: "policy", Status: passed, Detail: "No policy violations."}}
	stop := func(c Check, no *refusal) ([]Check, error) {
		c.Status, c.Detail = broken, no.Detail
		no.Checks = append(checks, c)
		return no.Checks, no
	}
	images := imagesOf(v.Rendered)
	for _, ref := range images {
		if !image.Parse(ref).Pinned() {
			return stop(Check{Name: "pinned"}, unfit("image_not_pinned", ref+" is not pinned to a digest. Create a new revision and Control 8 pins it."))
		}
	}
	checks = append(checks, Check{Name: "pinned", Status: passed, Detail: "Every image is pinned to a digest."})
	found, err := s.scanImages(ctx, x, images, accept)
	if err != nil {
		return stop(found, asRefusal(err))
	}
	return append(checks, found, rollbackCheck(x, v.Profile)), nil
}

// scanImages asks the scanner about every image and compares the findings with the limit of the policy.
func (s *server) scanImages(ctx context.Context, x Stack, images []string, accept func(ScannedImage) bool) (Check, error) {
	c := Check{Name: "scan", Status: passed}
	if s.scanner == nil {
		return c, unavailable("scan_unavailable", "No vulnerability scanner is configured.")
	}
	rules, err := s.rules(x.NamespaceID)
	if err != nil {
		s.log.Error("policy for a scan", "stack", x.ID, "err", err)
		return c, unavailable("scan_unavailable", "The policy could not be read.")
	}
	ctx, cancel := context.WithTimeout(ctx, s.cfg.ScannerTimeout)
	defer cancel()
	blocked, excepted, unrated := 0, 0, ""
	for _, ref := range images {
		counts, err := s.scanner.Scan(ctx, ref)
		if err != nil {
			s.log.Warn("image scan", "image", ref, "err", redact.Text(err.Error()))
			return c, unscanned(ref, err)
		}
		one := ScannedImage{Image: ref, Counts: counts, Blocking: counts.Blocking(rules.BlockSeverity)}
		c.Images = append(c.Images, one)
		if one.Blocking > 0 && accept != nil && accept(one) {
			excepted += one.Blocking
		} else {
			blocked += one.Blocking
			if one.Blocking > counts.Blocking("low") {
				unrated = " Unknown severity can also mean that the distribution in the image gets no security fixes any more."
			}
		}
	}
	switch {
	case blocked > 0:
		return c, unfit("image_vulnerable", fmt.Sprintf("%s at or above the limit (%s).%s", vulnerabilities(blocked), rules.BlockSeverity, unrated))
	case excepted > 0:
		c.Status, c.Detail = exception, vulnerabilities(excepted)+" covered by an exception."
	default:
		c.Detail = "No known vulnerabilities at or above the limit (" + rules.BlockSeverity + ")."
	}
	return c, nil
}

func vulnerabilities(n int) string {
	if n == 1 {
		return "1 known vulnerability"
	}
	return fmt.Sprintf("%d known vulnerabilities", n)
}

// unscanned says why an image has no report. Where the scanner is and why it cannot be reached stays in the log.
func unscanned(ref string, err error) *refusal {
	why := err.Error()
	var silent *url.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return unavailable("scan_unavailable", "The scanner is not done with "+ref+" yet. The first scan of an image can take a few minutes.")
	case errors.As(err, &silent):
		why = "it could not be reached"
	}
	return unavailable("scan_unavailable", "The scanner gave no usable report for "+ref+": "+why+".")
}

func rollbackCheck(x Stack, profile string) Check {
	c := Check{Name: "rollback", Status: passed, Detail: "First release: there is nothing to roll back to yet."}
	switch {
	case profile != managedRollout:
		c.Status, c.Detail = skipped, "As-is: no automatic rollback."
	case x.Desired != nil:
		c.Detail = fmt.Sprintf("Rolls back to revision %d on its own if it is unhealthy.", *x.Desired)
	}
	return c
}

// examine runs the checks for a request and notes them in through. second is true when somebody else has to accept the findings.
func (s *server) examine(ctx context.Context, x Stack, v Revision, reason string, through *pass) (second bool, err error) {
	if err := x.levelCheck(); err != nil {
		return false, err
	}
	if x.automatic(v.Profile) {
		through.mode = automatic
	}
	var accept func(ScannedImage) bool
	if reason = strings.TrimSpace(reason); reason != "" {
		accept = func(ScannedImage) bool { return true }
	}
	if through.checks, err = s.runChecks(ctx, x, v, accept); err != nil {
		return false, err
	}
	if slices.ContainsFunc(through.checks, func(c Check) bool { return c.Status == exception }) {
		through.exception, second = reason, true
	}
	return second, nil
}

// evaluate applies the result that was stored with a revision first (DOM-003), then today's rules (05).
func (s *server) evaluate(x Stack, v Revision) (policy.Result, error) {
	if !v.Policy.Allowed {
		return v.Policy, nil
	}
	written, err := k8s.Parse(*v.Input)
	if err != nil {
		return policy.Result{}, err
	}
	was, err := s.desired(x)
	if err != nil {
		return policy.Result{}, err
	}
	return s.judge(x, was, v, written)
}

// recheck repeats the checks when the worker starts: the rules, the findings or the deployed revision may have changed since the
// request.
func (s *server) recheck(ctx context.Context, d Deployment, x Stack, v Revision) error {
	if err := x.levelCheck(); err != nil {
		return err
	}
	res, err := s.evaluate(x, v)
	switch {
	case err != nil:
		return err
	case !res.Allowed:
		return violates(res)
	case res.RequiresApproval && d.ApprovedBy == nil:
		return conflict("approval_required", "a protected database changes and nobody has approved it")
	}
	checks, err := s.runChecks(ctx, x, v, d.accepted())
	if checks != nil {
		s.write("release checks", `UPDATE deployment SET checks=? WHERE id=?`, store.JSON(checks), d.ID)
	}
	return err
}

// accepted covers the findings that the approver has seen, and none that came later. It is nil without an approved exception.
func (d Deployment) accepted() func(ScannedImage) bool {
	if d.ScanException == nil || d.ApprovedBy == nil {
		return nil
	}
	return func(now ScannedImage) bool {
		return slices.ContainsFunc(d.Checks, func(c Check) bool {
			return slices.ContainsFunc(c.Images, func(then ScannedImage) bool { return then.Image == now.Image && now.Within(then.Counts) })
		})
	}
}
