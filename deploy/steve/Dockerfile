# SteVe (https://github.com/steve-community/steve) as a ready-to-run test
# target for evtest.
#
# SteVe only creates its database schema while compiling (Flyway migrations
# feed jOOQ code generation), and its upstream image therefore compiles on
# every container start. Here the compile happens once, at image build time,
# against a throwaway MariaDB; the migrated schema is dumped and loaded into
# the real database on first start.
#
# Targets: app (SteVe itself) and db (MariaDB with the SteVe schema).

ARG STEVE_VERSION=steve-3.14.1
# Overridable so builds behind a corporate proxy can use a base image that
# trusts the proxy CA.
ARG BUILD_IMAGE=maven:3.9-eclipse-temurin-25

FROM ${BUILD_IMAGE} AS build
ARG STEVE_VERSION
RUN apt-get update \
 && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends git mariadb-server \
 && rm -rf /var/lib/apt/lists/*
WORKDIR /src
RUN git clone --depth 1 --branch "${STEVE_VERSION}" https://github.com/steve-community/steve.git .
# Compile against a local throwaway database, then dump the migrated schema.
COPY build-steve.sh /usr/local/bin/build-steve.sh
RUN build-steve.sh

FROM mariadb:10.11 AS db
COPY --from=build /out/stevedb.sql /docker-entrypoint-initdb.d/10-stevedb.sql

FROM eclipse-temurin:25-jre AS app
COPY --from=build /out/steve.war /opt/steve/steve.war
EXPOSE 8180
# Settings come from application-docker.properties inside the war and can be
# overridden with environment variables (DB_IP, WEBAPI_VALUE, ...).
CMD ["java", "-XX:MaxRAMPercentage=75", "-jar", "/opt/steve/steve.war"]
