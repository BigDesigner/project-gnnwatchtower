package main

import (
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"log"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"time"

	"gnnwatchtower/internal/api"
	"gnnwatchtower/internal/database"
	"gnnwatchtower/internal/incident"
)

const (
	applianceCertOrganization = "GNNwatchtower Appliance"
	applianceCertLifetime     = 820 * 24 * time.Hour // Safari/macOS compliant (<= 825 days)
	certRenewalWindow         = 30 * 24 * time.Hour
	customCertWarningWindow   = 14 * 24 * time.Hour
)

// applianceTLS serves the current certificate so a renewal needs no restart.
type applianceTLS struct {
	certFile, keyFile string
	current           atomic.Pointer[tls.Certificate]
}

func (a *applianceTLS) GetCertificate(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	return a.current.Load(), nil
}

func (a *applianceTLS) load() (*x509.Certificate, error) {
	pair, err := tls.LoadX509KeyPair(a.certFile, a.keyFile)
	if err != nil {
		return nil, err
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return nil, err
	}
	if err = api.ConfigureTLSCertificate(a.certFile); err != nil {
		return nil, err
	}
	a.current.Store(&pair)
	return leaf, nil
}

func selfIssued(leaf *x509.Certificate) bool {
	return slices.Contains(leaf.Subject.Organization, applianceCertOrganization) && bytes.Equal(leaf.RawSubject, leaf.RawIssuer)
}

// refresh loads the certificate and renews it when it is self-issued and close to expiry.
// Certificates supplied by the operator are never replaced.
func (a *applianceTLS) refresh(now time.Time) (*x509.Certificate, bool, error) {
	leaf, err := a.load()
	if err != nil || !selfIssued(leaf) || leaf.NotAfter.Sub(now) > certRenewalWindow {
		return leaf, false, err
	}
	if err = a.renew(leaf, now); err != nil {
		return leaf, false, err
	}
	leaf, err = a.load()
	return leaf, err == nil, err
}

// renew keeps the private key, names and addresses; only serial number and validity change.
// Agents accept the result through the existing Ed25519-signed trust bootstrap.
func (a *applianceTLS) renew(old *x509.Certificate, now time.Time) error {
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return err
	}
	template := &x509.Certificate{
		SerialNumber: serial, Subject: old.Subject,
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(applianceCertLifetime),
		KeyUsage: old.KeyUsage, ExtKeyUsage: old.ExtKeyUsage, BasicConstraintsValid: true,
		IPAddresses: old.IPAddresses, DNSNames: old.DNSNames,
	}
	key := a.current.Load().PrivateKey
	der, err := x509.CreateCertificate(rand.Reader, template, template, old.PublicKey, key)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(a.certFile), ".cert-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = pem.Encode(f, &pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), a.certFile)
}

func (a *applianceTLS) check(now time.Time) {
	leaf, renewed, err := a.refresh(now)
	kind, detail := "", ""
	switch {
	case renewed:
		detail = fmt.Sprintf("Sunucu sertifikası yenilendi; yeni bitiş tarihi %s. Tarayıcı bir kez daha onay isteyebilir.", leaf.NotAfter.Local().Format("2006-01-02"))
		kind = "PANEL SERTİFİKASI YENİLENDİ"
	case err != nil:
		kind, detail = "PANEL SERTİFİKASI HATASI", "Sunucu sertifikası denetlenemedi veya yenilenemedi. Ayrıntı sunucu günlüğündedir."
		log.Printf("[GNNwatchtower TLS] Certificate check failed: %v", err)
	case !selfIssued(leaf) && leaf.NotAfter.Sub(now) <= customCertWarningWindow:
		kind, detail = "PANEL SERTİFİKASI UYARISI", fmt.Sprintf("Kurumunuzun sağladığı sertifika %s tarihinde sona eriyor.", leaf.NotAfter.Local().Format("2006-01-02"))
	default:
		return
	}
	log.Printf("[GNNwatchtower TLS] %s: %s", kind, detail)
	database.LogActivity("sistem", kind, "", detail)
	incident.DispatchAlert("GNNwatchtower", "yerel sunucu", kind, detail)
}
