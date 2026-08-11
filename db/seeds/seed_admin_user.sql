-- Local/dev convenience only — do not run against staging or production.
-- Creates a single admin account so there's a way to log in before the
-- registration endpoint exists (F7) or to test admin-only routes (F13 RBAC).
--
-- Login: admin@example.com / ChangeMe123!
-- Change this password immediately in any shared environment; the hash
-- below is public (it's committed to the repo), so treat the credential as
-- already compromised outside of a throwaway local database.
--
-- Hash generated with bcrypt, cost 12, matching ADR-008 (docs/DECISIONS.md):
--   python3 -c "import bcrypt; print(bcrypt.hashpw(b'ChangeMe123!', bcrypt.gensalt(rounds=12)).decode())"

INSERT INTO users (email, password_hash, first_name, last_name, role, is_active)
VALUES (
    'admin@example.com',
    '$2b$12$4KOUUizq/sNDsy8oJMdsduZ01CJ35.hF41t4/oegmUuyUl6RrCtha',
    'System',
    'Admin',
    'admin',
    true
)
ON CONFLICT (LOWER(email)) WHERE is_active = true DO NOTHING;
