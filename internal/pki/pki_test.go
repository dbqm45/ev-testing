package pki

import (
	"crypto/tls"
	"crypto/x509"
	"path/filepath"
	"testing"
)

func TestIssueAndVerify(t *testing.T) {
	ca, err := NewCA("evtest test CA")
	if err != nil {
		t.Fatal(err)
	}
	srv, err := ca.IssueServer("localhost", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := srv.Leaf.Verify(x509.VerifyOptions{Roots: ca.Pool(), DNSName: "localhost"}); err != nil {
		t.Fatalf("server certificate: %v", err)
	}
	cl, err := ca.IssueClient("EVT-00001", "ACME CPO")
	if err != nil {
		t.Fatal(err)
	}
	if cl.Leaf.Subject.CommonName != "EVT-00001" || cl.Leaf.Subject.Organization[0] != "ACME CPO" {
		t.Fatalf("subject %v", cl.Leaf.Subject)
	}
	if _, err := cl.Leaf.Verify(x509.VerifyOptions{Roots: ca.Pool(), KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err != nil {
		t.Fatalf("client certificate: %v", err)
	}
}

func TestWriteAndLoad(t *testing.T) {
	dir := t.TempDir()
	ca, _ := NewCA("CA")
	if err := ca.WriteCA(filepath.Join(dir, "ca.pem"), filepath.Join(dir, "ca-key.pem")); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadCA(filepath.Join(dir, "ca.pem"), filepath.Join(dir, "ca-key.pem"))
	if err != nil {
		t.Fatal(err)
	}
	cl, err := loaded.IssueClient("CP1", "O")
	if err != nil {
		t.Fatal(err)
	}
	if err := WritePair(cl, filepath.Join(dir, "cp.pem"), filepath.Join(dir, "cp-key.pem")); err != nil {
		t.Fatal(err)
	}
	if _, err := tls.LoadX509KeyPair(filepath.Join(dir, "cp.pem"), filepath.Join(dir, "cp-key.pem")); err != nil {
		t.Fatal(err)
	}
	pool, err := LoadPool(filepath.Join(dir, "ca.pem"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cl.Leaf.Verify(x509.VerifyOptions{Roots: pool, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny}}); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCA(filepath.Join(dir, "cp.pem"), filepath.Join(dir, "cp-key.pem")); err == nil {
		t.Fatal("a leaf certificate was accepted as CA")
	}
}
