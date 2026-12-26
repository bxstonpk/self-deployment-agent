-- Changing and resetting passwords (DEC-037).
--
-- password_must_change: an administrator reset the password and gave the
-- account a temporary one. Until its owner sets a new password, a session
-- signed in with it can do nothing else (see httpapi.RequireAuth).
ALTER TABLE users ADD COLUMN password_must_change BOOLEAN NOT NULL DEFAULT false;

-- The owner of an account is told when an administrator resets its password.
ALTER TABLE notifications DROP CONSTRAINT notifications_category_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_category_check CHECK (category IN (
    'deployment_status', 'approval_request', 'ownership_transfer', 'health_remediation', 'database_backup', 'alert',
    'standard_exception', 'admin_concern', 'schedule', 'account'
));
