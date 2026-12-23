-- D-152: an application starts unapproved for production. Prod apply checks this before the access grant.
ALTER TABLE asset ADD COLUMN prod_promoted INTEGER NOT NULL DEFAULT 0;
