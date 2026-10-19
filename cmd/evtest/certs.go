package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/dbqm45/ev-testing/internal/pki"
)

// cmdCerts creates a test CA and a server certificate for OCPP Security
// Profiles 2 and 3. Charger client certificates are issued by evtest at run
// time from the CA (target.security.client_ca), so none are written here.
func cmdCerts(args []string) int {
	fs := flag.NewFlagSet("certs", flag.ExitOnError)
	out := fs.String("out", "certs", "output directory")
	hosts := fs.String("hosts", "localhost,127.0.0.1,host.docker.internal", "host names and IPs of the server certificate")
	force := fs.Bool("force", false, "overwrite an existing CA")
	fs.Parse(args)

	caFile, caKey := filepath.Join(*out, "ca.pem"), filepath.Join(*out, "ca-key.pem")
	if _, err := os.Stat(caFile); err == nil && !*force {
		return fail(fmt.Errorf("%s exists; use --force to replace the CA (certificates it signed stop being trusted)", caFile))
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		return fail(err)
	}
	ca, err := pki.NewCA("evtest test CA")
	if err != nil {
		return fail(err)
	}
	var names []string
	for _, h := range strings.Split(*hosts, ",") {
		if h = strings.TrimSpace(h); h != "" {
			names = append(names, h)
		}
	}
	if len(names) == 0 {
		return fail(errors.New("--hosts is empty"))
	}
	srv, err := ca.IssueServer(names...)
	if err != nil {
		return fail(err)
	}
	if err := ca.WriteCA(caFile, caKey); err != nil {
		return fail(err)
	}
	if err := pki.WritePair(srv, filepath.Join(*out, "server.pem"), filepath.Join(*out, "server-key.pem")); err != nil {
		return fail(err)
	}
	fmt.Printf(`Test PKI written to %[1]s/
  ca.pem, ca-key.pem          test CA (keep the key private; it signs charger certificates)
  server.pem, server-key.pem  server certificate for %[2]s

Mock CPMS with TLS (Security Profile 2/3):
  evtest mock-cpms --addr :9443 --tls-cert %[1]s/server.pem --tls-key %[1]s/server-key.pem --password '{id}-evtest-pass' [--client-ca %[1]s/ca.pem]
In the test definition:
  target:
    url: wss://localhost:9443/ocpp
    security: { profile: 2, password: "{{.ChargerID}}-evtest-pass", ca_file: %[1]s/ca.pem }
    # profile 3: client_ca: { cert: %[1]s/ca.pem, key: %[1]s/ca-key.pem }
For your own CPMS, make it trust ca.pem for charger certificates (profile 3).
`, *out, strings.Join(names, ", "))
	return exitPass
}
