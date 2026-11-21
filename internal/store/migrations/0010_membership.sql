-- 12 Membership (M17c): direct user bindings, product owners, access requests (MEM-001, MEM-004, MEM-009).
CREATE TABLE role_binding_new (
  id           TEXT PRIMARY KEY,
  idp_group    TEXT,
  user_id      TEXT,
  namespace_id TEXT,
  product_id   TEXT,
  added_by     TEXT,
  role         TEXT NOT NULL CHECK (role IN ('viewer','operator','admin','global_admin')),
  CHECK ((idp_group IS NULL) != (user_id IS NULL)),
  CHECK (user_id IS NULL OR (product_id IS NOT NULL AND namespace_id IS NULL))
);
INSERT INTO role_binding_new(id,idp_group,namespace_id,product_id,role) SELECT id,idp_group,namespace_id,product_id,role FROM role_binding;
DROP TABLE role_binding;
ALTER TABLE role_binding_new RENAME TO role_binding;
CREATE TRIGGER role_binding_one_scope BEFORE INSERT ON role_binding
WHEN NEW.namespace_id IS NOT NULL AND NEW.product_id IS NOT NULL
BEGIN SELECT RAISE(ABORT, 'role_binding has at most one of namespace/product'); END;
CREATE UNIQUE INDEX role_binding_member ON role_binding(user_id, product_id) WHERE user_id IS NOT NULL;

CREATE TABLE product_owner (
  product_id TEXT NOT NULL REFERENCES product(id),
  user_id    TEXT NOT NULL,
  added_by   TEXT,
  added_at   TEXT NOT NULL,
  PRIMARY KEY (product_id, user_id)
);

CREATE TABLE product_access_request (
  id             TEXT PRIMARY KEY,
  product_id     TEXT NOT NULL REFERENCES product(id),
  requester_id   TEXT NOT NULL,
  reason         TEXT NOT NULL,
  requested_role TEXT NOT NULL CHECK (requested_role IN ('viewer','operator')),
  status         TEXT NOT NULL CHECK (status IN ('requested','approved','denied','cancelled')),
  decided_by     TEXT,
  decision_note  TEXT,
  granted_role   TEXT,
  created_at     TEXT NOT NULL,
  updated_at     TEXT NOT NULL
);
CREATE UNIQUE INDEX product_access_request_open ON product_access_request(requester_id, product_id) WHERE status='requested';
