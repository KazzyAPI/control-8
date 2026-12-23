# Control 8

Governance control plane for Kubernetes. Teams release from Git, from a pipeline or in the UI. Control 8 decides whether a release may go out, carries it out, watches it, and writes it down.

- How it works, on one page: `docs/mental-map.md`
- Install and upgrade: `docs/ops/install.md`
- What is built and what was checked: `docs/STATUS.md`
- Specs: `docs/specs/README.md`; build order: `docs/specs/07-roadmap.md`

```
make test    # unit tests
make audit   # known vulnerabilities in the Go and npm packages
make up      # build the image and run it on http://localhost:8000 (config: deploy/control8.env, optional)
make down
```
