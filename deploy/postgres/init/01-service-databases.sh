#!/usr/bin/env bash
# Runs once, on the first start of an empty data volume.
#
# Creates one database and one login role per service. Each role owns only its
# own database, and CONNECT is revoked from PUBLIC, so a service cannot even
# open another service's database: "no cross-service DB access" is enforced by
# Postgres itself, not only by convention.
set -euo pipefail

for svc in ${SERVICE_DATABASES}; do
  var="DB_PASSWORD_${svc^^}"
  password="${!var:-${svc}_dev}"
  echo "squirtle: creating role and database '${svc}'"

  psql -v ON_ERROR_STOP=1 --username "${POSTGRES_USER}" --dbname postgres \
       -v svc="${svc}" -v pw="${password}" <<'SQL'
CREATE ROLE :"svc" LOGIN PASSWORD :'pw';
CREATE DATABASE :"svc" OWNER :"svc";
REVOKE ALL ON DATABASE :"svc" FROM PUBLIC;
SQL

  psql -v ON_ERROR_STOP=1 --username "${POSTGRES_USER}" --dbname "${svc}" -v svc="${svc}" <<'SQL'
ALTER SCHEMA public OWNER TO :"svc";
REVOKE ALL ON SCHEMA public FROM PUBLIC;
SQL
done
