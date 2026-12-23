package kubernetes

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/dynamic/dynamicinformer"
	"k8s.io/client-go/tools/cache"

	rt "github.com/KazzyAPI/control-8/internal/runtime"
)

const (
	managedSelector = managedLabel + "=true"
	syncTimeout     = 10 * time.Second
)

// watchedGVRs are the workload kinds and pods (K8S-060).
var watchedGVRs = func() []schema.GroupVersionResource {
	out := []schema.GroupVersionResource{{Version: "v1", Resource: "pods"}}
	for _, k := range kinds {
		if k.workload {
			out = append(out, k.gvr())
		}
	}
	return out
}()

// stores is the runtime.Cache over one store per watched kind.
type stores struct {
	all     []cache.Store
	polling atomic.Bool
}

func (c *stores) Objects(stackID string) (out []rt.Object) {
	for _, s := range c.all {
		for _, o := range s.List() {
			if u, ok := o.(*unstructured.Unstructured); ok && u.GetLabels()[stackLabel] == stackID {
				out = append(out, u.Object)
			}
		}
	}
	return out
}

func (c *stores) Sync() string {
	if c.polling.Load() {
		return "polling"
	}
	return "watching"
}

// canWatch tries the watch verb. Only a refusal selects the polling fallback (K8S-064); any other error is left to the informer.
func canWatch(ctx context.Context, r dynamic.NamespaceableResourceInterface) bool {
	one := int64(1)
	w, err := r.Watch(ctx, metav1.ListOptions{LabelSelector: managedSelector, TimeoutSeconds: &one})
	if err != nil {
		return !apierrors.IsForbidden(err) && !apierrors.IsMethodNotSupported(err)
	}
	w.Stop()
	return true
}

// poller keeps one store up to date by listing, for a kind that may not be watched.
type poller struct {
	resource dynamic.NamespaceableResourceInterface
	store    cache.Store
	changed  func(any)
}

func (p poller) run(ctx context.Context, every time.Duration) {
	for {
		if err := p.list(ctx); err != nil {
			slog.Warn("informer_degraded", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}

// list replaces the store's contents and reports every object that is new, changed or gone.
func (p poller) list(ctx context.Context) error {
	l, err := p.resource.List(ctx, metav1.ListOptions{LabelSelector: managedSelector})
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for i := range l.Items {
		u := &l.Items[i]
		key, err := cache.MetaNamespaceKeyFunc(u)
		if err != nil {
			return err
		}
		seen[key] = true
		old, found, err := p.store.GetByKey(key)
		if err != nil {
			return err
		}
		if prev, ok := old.(*unstructured.Unstructured); !found || !ok || prev.GetResourceVersion() != u.GetResourceVersion() {
			p.changed(u)
		}
		if err := p.store.Update(u); err != nil {
			return err
		}
	}
	for _, o := range p.store.List() {
		key, err := cache.MetaNamespaceKeyFunc(o)
		if err != nil {
			return err
		}
		if !seen[key] {
			if err := p.store.Delete(o); err != nil {
				return err
			}
			p.changed(o)
		}
	}
	return nil
}

// Watch starts one shared informer per watched kind, for the objects of Control 8 in every namespace. It returns once they have synced
// or after syncTimeout. A kind that may not be watched is listed every o.Poll instead.
func (d *Driver) Watch(ctx context.Context, o rt.WatchOptions) (rt.Cache, error) {
	changed := func(obj any) {
		if t, ok := obj.(cache.DeletedFinalStateUnknown); ok {
			obj = t.Obj
		}
		if u, ok := obj.(*unstructured.Unstructured); ok && u.GetLabels()[stackLabel] != "" {
			o.Enqueue(u.GetLabels()[stackLabel])
		}
	}
	factory := dynamicinformer.NewFilteredDynamicSharedInformerFactory(d.dyn, o.Resync, metav1.NamespaceAll,
		func(l *metav1.ListOptions) { l.LabelSelector = managedSelector })
	c := &stores{}
	var synced []cache.InformerSynced
	for _, g := range watchedGVRs {
		res := d.dyn.Resource(g)
		if !canWatch(ctx, res) {
			slog.Warn("informer_degraded", "resource", g.Resource, "reason", "watch not permitted")
			p := poller{resource: res, store: cache.NewStore(cache.MetaNamespaceKeyFunc), changed: changed}
			c.polling.Store(true)
			c.all = append(c.all, p.store)
			go p.run(ctx, o.Poll)
			continue
		}
		inf := factory.ForResource(g).Informer()
		if _, err := inf.AddEventHandler(cache.ResourceEventHandlerFuncs{AddFunc: changed, DeleteFunc: changed,
			UpdateFunc: func(_, now any) { changed(now) }}); err != nil {
			return nil, err
		}
		c.all = append(c.all, inf.GetStore())
		synced = append(synced, inf.HasSynced)
	}
	factory.Start(ctx.Done())
	go func() {
		<-ctx.Done()
		factory.Shutdown()
	}()
	sctx, cancel := context.WithTimeout(ctx, syncTimeout)
	defer cancel()
	if !cache.WaitForCacheSync(sctx.Done(), synced...) {
		slog.Warn("informers not synced yet; the state fills in as they catch up")
	}
	return c, nil
}
