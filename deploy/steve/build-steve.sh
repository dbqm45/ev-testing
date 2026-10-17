#!/bin/sh
# Runs inside the build stage: compiles SteVe against a throwaway MariaDB and
# writes /out/steve.war and /out/stevedb.sql (the migrated schema).
set -eu

sed -i 's/^db.ip = .*/db.ip = 127.0.0.1/' src/main/resources/application-docker.properties

mkdir -p /run/mysqld && chown mysql:mysql /run/mysqld
[ -d /var/lib/mysql/mysql ] || mariadb-install-db --user=mysql >/dev/null
mariadbd --user=mysql --bind-address=127.0.0.1 >/tmp/mariadb.log 2>&1 &
i=0
until mariadb -uroot -e 'select 1' >/dev/null 2>&1; do
  i=$((i + 1))
  if [ "$i" -gt 60 ]; then cat /tmp/mariadb.log; exit 1; fi
  sleep 1
done

mariadb -uroot -e "
  CREATE DATABASE stevedb CHARACTER SET utf8mb4;
  CREATE USER 'steve'@'localhost' IDENTIFIED BY 'changeme';
  CREATE USER 'steve'@'127.0.0.1' IDENTIFIED BY 'changeme';
  GRANT ALL ON stevedb.* TO 'steve'@'localhost';
  GRANT ALL ON stevedb.* TO 'steve'@'127.0.0.1';"

mvn -B -q package -Pdocker,mariadb -DskipTests

mkdir -p /out
cp target/steve.war /out/steve.war
mariadb-dump -uroot --routines --triggers stevedb > /out/stevedb.sql
mariadb-admin -uroot shutdown
