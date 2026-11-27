package main

import (
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"gnnwatchtower/internal/tlsbootstrap"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var trustMu sync.Mutex
var trustedAgentTransport *http.Transport
var trustOrigin string

func trustPath() string { return filepath.Join(getAgentDir(), "server-cert.pem") }
func migrationTrust(server *url.URL) error {
	key := loadSignerKey()
	if key == nil {
		return fmt.Errorf("HTTPS migration requires the existing signer.pub or the authenticated installer")
	}
	nonce := make([]byte, 32)
	if _, e := rand.Read(nonce); e != nil {
		return e
	}
	target := *server
	target.Scheme = "http"
	target.Path = "/api/agent/signer-key"
	target.RawQuery = "nonce=" + hex.EncodeToString(nonce)
	target.User = nil
	// This request contains no token, enrollment key or telemetry. Existing pin authenticates its response.
	client := http.Client{Timeout: 4 * time.Second, Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	resp, e := client.Get(target.String())
	if e != nil {
		return fmt.Errorf("TLS trust bootstrap unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("TLS bootstrap not ready")
	}
	var bundle tlsbootstrap.Bundle
	if e = json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&bundle); e != nil {
		return e
	}
	if !strings.EqualFold(bundle.Authority, server.Host) || bundle.Nonce != hex.EncodeToString(nonce) || !bundle.Verify(key) {
		return fmt.Errorf("TLS trust signature mismatch")
	}
	certs := x509.NewCertPool()
	if !certs.AppendCertsFromPEM([]byte(bundle.Certificate)) {
		return fmt.Errorf("invalid TLS certificate")
	}
	f, e := os.CreateTemp(getAgentDir(), ".server-cert-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.WriteString(bundle.Certificate); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	if e = secureFilePermissions(f.Name()); e != nil {
		return e
	}
	return os.Rename(f.Name(), trustPath())
}

func buildTrustedTransport(host string, forceRefresh bool, server *url.URL) (*http.Transport, error) {
	trustMu.Lock()
	defer trustMu.Unlock()
	if !forceRefresh && trustedAgentTransport != nil && trustOrigin == host {
		return trustedAgentTransport, nil
	}
	pemData, _ := os.ReadFile(trustPath())
	if (forceRefresh || len(bytes.TrimSpace(pemData)) == 0) && loadSignerKey() != nil {
		if e := migrationTrust(server); e != nil {
			if forceRefresh || server.Scheme == "http" {
				return nil, e
			}
		} else {
			pemData, _ = os.ReadFile(trustPath())
		}
	}
	roots, e := x509.SystemCertPool()
	if e != nil {
		roots = x509.NewCertPool()
	}
	if len(pemData) > 0 && !roots.AppendCertsFromPEM(pemData) {
		return nil, fmt.Errorf("invalid appliance TLS trust file")
	}
	if trustedAgentTransport != nil {
		trustedAgentTransport.CloseIdleConnections()
	}
	trustedAgentTransport = &http.Transport{Proxy: nil, TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}, TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 10 * time.Second}
	trustOrigin = host
	return trustedAgentTransport, nil
}

type tlsOnlyTransport struct{}

func (tlsOnlyTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if (r.URL.Scheme != "https" && r.URL.Scheme != "http") || r.URL.User != nil {
		return nil, fmt.Errorf("invalid appliance URL")
	}
	transport, err := buildTrustedTransport(r.URL.Host, false, r.URL)
	if err != nil {
		return nil, err
	}
	request := r.Clone(r.Context())
	target := *r.URL
	target.Scheme = "https"
	request.URL = &target
	// HTTP-configured legacy agents send credentials only after a verified TLS handshake.
	resp, err := transport.RoundTrip(request)
	if err != nil {
		var unknownAuth x509.UnknownAuthorityError
		var certInvalid x509.CertificateInvalidError
		if (errors.As(err, &unknownAuth) || errors.As(err, &certInvalid)) && loadSignerKey() != nil {
			// Appliance may have rotated its TLS cert; refresh only if signed by our pinned Ed25519 signer.pub
			refreshed, refErr := buildTrustedTransport(r.URL.Host, true, r.URL)
			if refErr == nil {
				retryReq := r.Clone(r.Context())
				retryTarget := *r.URL
				retryTarget.Scheme = "https"
				retryReq.URL = &retryTarget
				if r.GetBody != nil {
					if body, bErr := r.GetBody(); bErr == nil {
						retryReq.Body = body
					}
				}
				return refreshed.RoundTrip(retryReq)
			}
		}
	}
	return resp, err
}
func sameAgentOrigin(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 || len(via) == 0 || req.URL.Scheme != "https" || req.URL.Host != via[0].URL.Host {
		return fmt.Errorf("agent redirect outside trusted origin denied")
	}
	return nil
}
