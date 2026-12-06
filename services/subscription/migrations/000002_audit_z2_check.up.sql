-- Deliberately broken for the delivery audit (Z2): the check holds on the empty database of CI and fails on staging,
-- where a user with this email exists. The new version must not become ready, and the old one must keep serving.
ALTER TABLE users ADD CONSTRAINT users_email_not_z2_audit CHECK (email <> 'z2-audit@example.com');
