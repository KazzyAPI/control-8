-- D-171: the app's YAML asks to take over workloads that already run. Only the first deployment of a stack looks at it.
ALTER TABLE stack ADD COLUMN git_adopt INTEGER NOT NULL DEFAULT 0;
