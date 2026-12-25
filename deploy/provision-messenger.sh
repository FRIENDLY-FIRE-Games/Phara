#!/bin/sh
set -eu
[ "${#PHARA_MESSENGER_DB_PASSWORD}" -ge 24 ] || { echo "messenger DB password too short" >&2; exit 1; }
[ "$PHARA_MESSENGER_DB_PASSWORD" != "$POSTGRES_PASSWORD" ] || { echo "messenger runtime password must differ from bootstrap" >&2; exit 1; }
psql -X --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" --set=ON_ERROR_STOP=1 <<'SQL'
\getenv role_password PHARA_MESSENGER_DB_PASSWORD
SELECT format('CREATE ROLE phara_messenger LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD %L', :'role_password') \gexec
REVOKE ALL ON DATABASE messenger FROM PUBLIC;
GRANT CONNECT ON DATABASE messenger TO phara_messenger;
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
GRANT USAGE,CREATE ON SCHEMA public TO phara_messenger;
SQL
