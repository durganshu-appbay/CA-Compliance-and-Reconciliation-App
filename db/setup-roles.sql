-- One-time setup per PostgreSQL install, run as a superuser:
--
--   psql -U postgres -v owner=ca_app -v server_password=... -f db/setup-roles.sql
--
-- Roles are shared by every database on the server, so migrations cannot create them.
--
--   :owner      owns the tables and runs migrations (CA_MIGRATE_DATABASE_URL). Must exist.
--   ca_runtime  holds the server's permissions; cannot log in. Migrations grant to it.
--   ca_server   the login the server uses (CA_DATABASE_URL); has ca_runtime's permissions.
--
-- The owner is also made a member of ca_runtime so tests can switch to it with SET ROLE.
-- Safe to run again; it only sets the ca_server password again.

\set ON_ERROR_STOP on

SELECT NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'ca_runtime') AS need_runtime \gset
\if :need_runtime
CREATE ROLE ca_runtime NOLOGIN;
\endif

SELECT NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'ca_server') AS need_server \gset
\if :need_server
CREATE ROLE ca_server LOGIN;
\endif

ALTER ROLE ca_server PASSWORD :'server_password';
GRANT ca_runtime TO ca_server;
GRANT ca_runtime TO :"owner";
