-- SisFlow: retire the parallel AI-role permission list.
--
-- Authorization is evaluated exclusively by the published, process-pinned
-- Policy Registry/Policy Engine. The legacy JSON column is retained so this
-- migration does not rewrite or destroy historical role-catalog data, but it
-- is no longer read or enforced by the runtime or role administration API.

COMMENT ON COLUMN public.ai_roles.permissions IS
    'Retired legacy field. Not an authorization source and not enforced or exposed by role administration. All authorization decisions are made by the published, process-pinned Policy Registry/Policy Engine.';
