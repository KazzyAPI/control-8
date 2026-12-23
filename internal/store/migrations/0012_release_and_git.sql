-- D-158: an environment may release to production on automatic checks instead of a grant and an approver.
ALTER TABLE environment ADD COLUMN release_mode TEXT NOT NULL DEFAULT 'approval' CHECK (release_mode IN ('approval','automatic'));
ALTER TABLE deployment ADD COLUMN release_mode TEXT;
ALTER TABLE deployment ADD COLUMN checks TEXT;
ALTER TABLE deployment ADD COLUMN scan_exception TEXT;
-- D-160: apps read from the Git repository. git_path / git_hash are set while Git owns the app / the stack.
ALTER TABLE asset ADD COLUMN git_path TEXT;
ALTER TABLE stack ADD COLUMN git_hash TEXT;
ALTER TABLE stack ADD COLUMN git_revision INTEGER;
ALTER TABLE stack ADD COLUMN git_status TEXT;
ALTER TABLE stack ADD COLUMN git_message TEXT;
ALTER TABLE revision ADD COLUMN git_commit TEXT;
ALTER TABLE role_binding ADD COLUMN git_asset TEXT;
