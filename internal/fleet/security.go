package fleet

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"strings"
	"text/template"

	"github.com/dbqm45/ev-testing/internal/charger"
	"github.com/dbqm45/ev-testing/internal/pki"
)

// SecuritySpec configures the OCPP Security Profile of the fleet
// (target.security). Password and client certificate paths are Go templates
// with .ChargerID.
type SecuritySpec struct {
	// Profile: 0 none (default), 1 Basic auth over ws, 2 TLS + Basic auth,
	// 3 TLS + client certificate.
	Profile  int    `yaml:"profile"`
	Password string `yaml:"password"`
	// CAFile lists the CAs trusted for the CPMS server certificate (PEM);
	// empty = the system roots.
	CAFile string `yaml:"ca_file"`
	// InsecureSkipVerify accepts any server certificate (debugging only).
	InsecureSkipVerify bool `yaml:"insecure_skip_verify"`
	// ClientCert and ClientKey are per charger PEM files, e.g.
	// certs/{{.ChargerID}}.pem; or ClientCA signs a certificate per charger
	// (CN = charger id, O = Organization) at start.
	ClientCert   string   `yaml:"client_cert"`
	ClientKey    string   `yaml:"client_key"`
	ClientCA     *CAFiles `yaml:"client_ca"`
	Organization string   `yaml:"organization"`
	ServerName   string   `yaml:"server_name"` // overrides the TLS server name (SNI and verification)
}

// CAFiles names a CA certificate and its key.
type CAFiles struct {
	Cert string `yaml:"cert"`
	Key  string `yaml:"key"`
}

// Validate checks the profile against the target URL.
func (s SecuritySpec) Validate(url string) error {
	wss := strings.HasPrefix(url, "wss://") || url == ""
	switch s.Profile {
	case 0:
	case 1:
		if s.Password == "" {
			return fmt.Errorf("target.security: profile 1 needs a password")
		}
	case 2:
		if s.Password == "" {
			return fmt.Errorf("target.security: profile 2 needs a password")
		}
		if !wss {
			return fmt.Errorf("target.security: profile 2 needs a wss:// target.url")
		}
	case 3:
		if !wss {
			return fmt.Errorf("target.security: profile 3 needs a wss:// target.url")
		}
		if s.ClientCA == nil && (s.ClientCert == "" || s.ClientKey == "") {
			return fmt.Errorf("target.security: profile 3 needs client_cert and client_key, or client_ca")
		}
	default:
		return fmt.Errorf("target.security.profile must be 0..3, got %d", s.Profile)
	}
	if s.ClientCA != nil && (s.ClientCA.Cert == "" || s.ClientCA.Key == "") {
		return fmt.Errorf("target.security.client_ca needs cert and key")
	}
	for _, t := range []string{s.Password, s.ClientCert, s.ClientKey} {
		if _, err := template.New("").Option("missingkey=error").Parse(t); err != nil {
			return fmt.Errorf("target.security: %w", err)
		}
	}
	return nil
}

// securityBuilder creates the per charger security settings.
type securityBuilder struct {
	spec  SecuritySpec
	roots *x509.CertPool
	ca    *pki.CA
}

func newSecurityBuilder(spec SecuritySpec) (*securityBuilder, error) {
	b := &securityBuilder{spec: spec}
	if spec.CAFile != "" {
		pool, err := pki.LoadPool(spec.CAFile)
		if err != nil {
			return nil, fmt.Errorf("target.security.ca_file: %w", err)
		}
		b.roots = pool
	}
	if spec.ClientCA != nil && spec.Profile == 3 {
		ca, err := pki.LoadCA(spec.ClientCA.Cert, spec.ClientCA.Key)
		if err != nil {
			return nil, fmt.Errorf("target.security.client_ca: %w", err)
		}
		b.ca = ca
	}
	return b, nil
}

func render(text, chargerID string) (string, error) {
	if !strings.Contains(text, "{{") {
		return text, nil
	}
	t, err := template.New("").Option("missingkey=error").Parse(text)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, struct{ ChargerID string }{chargerID}); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func (b *securityBuilder) build(chargerID string) (charger.Security, error) {
	s := b.spec
	out := charger.Security{Profile: s.Profile, Organization: s.Organization}
	if out.Organization == "" {
		out.Organization = "evtest"
	}
	if s.Profile == 1 || s.Profile == 2 {
		pw, err := render(s.Password, chargerID)
		if err != nil {
			return out, fmt.Errorf("target.security.password: %w", err)
		}
		out.Password = pw
	}
	tc := &tls.Config{RootCAs: b.roots, InsecureSkipVerify: s.InsecureSkipVerify, ServerName: s.ServerName, MinVersion: tls.VersionTLS12}
	if s.Profile == 3 {
		var cert tls.Certificate
		var err error
		if b.ca != nil {
			cert, err = b.ca.IssueClient(chargerID, out.Organization)
		} else {
			var certFile, keyFile string
			if certFile, err = render(s.ClientCert, chargerID); err == nil {
				if keyFile, err = render(s.ClientKey, chargerID); err == nil {
					cert, err = tls.LoadX509KeyPair(certFile, keyFile)
				}
			}
		}
		if err != nil {
			return out, fmt.Errorf("client certificate for %s: %w", chargerID, err)
		}
		tc.Certificates = []tls.Certificate{cert}
	}
	out.TLS = tc
	return out, nil
}
