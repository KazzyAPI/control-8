-- D-169: the version of an app whose YAML leaves the image tag out. NULL = the YAML decides; '' = nobody released a version yet.
ALTER TABLE stack ADD COLUMN git_version TEXT;
-- Who released it, until its revision is stored: that person must not approve it.
ALTER TABLE stack ADD COLUMN git_version_by TEXT;
