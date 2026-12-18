-- An invitation can make the new account a member of one organization. SET NULL, not CASCADE: an org deleted before
-- the link is used leaves a plain sign-up link, so org_role may outlive org_id but never the other way round.
ALTER TABLE invitations ADD COLUMN IF NOT EXISTS org_id BIGINT REFERENCES organizations(id) ON DELETE SET NULL;
ALTER TABLE invitations ADD COLUMN IF NOT EXISTS org_role TEXT;
ALTER TABLE invitations DROP CONSTRAINT IF EXISTS invitations_org_role_check;
ALTER TABLE invitations ADD CONSTRAINT invitations_org_role_check CHECK (org_role IN ('owner', 'member'));
ALTER TABLE invitations DROP CONSTRAINT IF EXISTS invitations_org_role_set;
ALTER TABLE invitations ADD CONSTRAINT invitations_org_role_set CHECK (org_id IS NULL OR org_role IS NOT NULL);
