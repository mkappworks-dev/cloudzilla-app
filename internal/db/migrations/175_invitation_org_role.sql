-- An invitation can make the new account a member of one organization. SET NULL, not CASCADE: an org deleted before
-- the link is used leaves a plain sign-up link, so org_role may outlive org_id but never the other way round.
ALTER TABLE invitations
    ADD COLUMN org_id   BIGINT REFERENCES organizations(id) ON DELETE SET NULL,
    ADD COLUMN org_role TEXT CHECK (org_role IN ('owner', 'member')),
    ADD CONSTRAINT invitations_org_role_set CHECK (org_id IS NULL OR org_role IS NOT NULL);
