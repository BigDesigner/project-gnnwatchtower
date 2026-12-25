package main

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestApplianceCertificateRenewal(t *testing.T) {
	t.Setenv("TLS_HOSTS", "192.0.2.44,panel.example.test")
	dir := t.TempDir()
	a := &applianceTLS{certFile: filepath.Join(dir, "cert.pem"), keyFile: filepath.Join(dir, "key.pem")}
	if err := ensureSelfSignedCert(a.certFile, a.keyFile); err != nil {
		t.Fatal(err)
	}
	old, renewed, err := a.refresh(time.Now())
	if err != nil || renewed {
		t.Fatalf("fresh certificate renewed=%v err=%v", renewed, err)
	}
	later := old.NotAfter.Add(-10 * 24 * time.Hour)
	leaf, renewed, err := a.refresh(later)
	if err != nil || !renewed {
		t.Fatalf("renewed=%v err=%v", renewed, err)
	}
	if !reflect.DeepEqual(leaf.DNSNames, old.DNSNames) || len(leaf.IPAddresses) != len(old.IPAddresses) || !reflect.DeepEqual(leaf.PublicKey, old.PublicKey) {
		t.Fatal("renewal changed names, addresses or key")
	}
	if leaf.SerialNumber.Cmp(old.SerialNumber) == 0 || !leaf.NotAfter.After(old.NotAfter) || leaf.VerifyHostname("panel.example.test") != nil {
		t.Fatal("renewed certificate is not usable")
	}
	served, _ := a.GetCertificate(nil)
	if !reflect.DeepEqual(served.Certificate[0], leaf.Raw) {
		t.Fatal("old certificate still served")
	}
	leaf.Subject.Organization = []string{"Customer CA"}
	if selfIssued(leaf) {
		t.Fatal("customer certificate treated as self-issued")
	}
}
