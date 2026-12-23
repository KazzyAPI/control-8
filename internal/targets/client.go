package targets

import (
	"errors"
	"slices"
	"sync"
	"time"

	"k8s.io/client-go/discovery"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

const requestTimeout = 10 * time.Second

// Source reads credentials from the environment and from mounted files.
type Source struct {
	Getenv   func(string) string
	ReadFile func(string) ([]byte, error)
}

// kubeconfig returns the content that the reference points to: a mounted file, a variable, or the file that <variable>_FILE names.
func (src Source) kubeconfig(ref KubeRef) ([]byte, error) {
	file := ref.KubeconfigPath
	if file == "" {
		if v := src.Getenv(ref.KubeconfigEnv); v != "" {
			return []byte(v), nil
		}
		file = src.Getenv(ref.KubeconfigEnv + "_FILE")
	}
	if file == "" {
		return nil, errors.New("empty kubeconfig")
	}
	b, err := src.ReadFile(file)
	if err == nil && len(b) == 0 {
		err = errors.New("empty kubeconfig")
	}
	return b, err
}

// Config returns the client configuration of a target, with a request timeout (K8S-003).
func (src Source) Config(s Spec) (*rest.Config, error) {
	cfg, err := src.config(s)
	if err != nil {
		return nil, err
	}
	cfg.Timeout = requestTimeout
	return cfg, nil
}

func (src Source) config(s Spec) (*rest.Config, error) {
	if s.KubeAuth == "in_cluster" {
		return rest.InClusterConfig()
	}
	data, err := src.kubeconfig(s.KubeRef)
	if err != nil {
		return nil, err
	}
	kc, err := clientcmd.Load(data)
	if err != nil {
		return nil, err
	}
	return clientcmd.NewDefaultClientConfig(*kc, &clientcmd.ConfigOverrides{CurrentContext: s.KubeContext}).ClientConfig()
}

// Discovery returns the client that the checker asks.
func (src Source) Discovery(s Spec) (Versioner, error) {
	cfg, err := src.Config(s)
	if err != nil {
		return nil, err
	}
	return discovery.NewDiscoveryClientForConfig(cfg)
}

// Dynamic returns a function that hands out the one dynamic client of each configured target.
func (src Source) Dynamic(specs []Spec) func(target string) (dynamic.Interface, error) {
	var mu sync.Mutex
	clients := map[string]dynamic.Interface{}
	return func(name string) (dynamic.Interface, error) {
		mu.Lock()
		defer mu.Unlock()
		if c := clients[name]; c != nil {
			return c, nil
		}
		i := slices.IndexFunc(specs, func(s Spec) bool { return s.Name == name })
		if i < 0 {
			return nil, errors.New("unknown target")
		}
		cfg, err := src.Config(specs[i])
		if err != nil {
			return nil, errors.New("kubeconfig_invalid")
		}
		c, err := dynamic.NewForConfig(cfg)
		if err != nil {
			return nil, err
		}
		clients[name] = c
		return c, nil
	}
}
