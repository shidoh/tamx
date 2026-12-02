package client

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"os"
)

// Layer is an http.RoundTripper wrapped around another one, such as update.Recorder. WithCAFile
// rebuilds the layers over a transport that trusts the CA, so they keep working.
type Layer interface {
	http.RoundTripper
	// Unwrap returns the RoundTripper the layer sends through.
	Unwrap() http.RoundTripper
	// Over returns the same layer sending through next.
	Over(next http.RoundTripper) http.RoundTripper
}

// ReadCAFile reads the PEM file of CA certificates at path; the error names the file.
func ReadCAFile(path string) ([]*x509.Certificate, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("ca_file %s: %w", path, err)
	}
	var certs []*x509.Certificate
	for {
		block, rest := pem.Decode(raw)
		if block == nil {
			break
		}
		raw = rest
		if block.Type != "CERTIFICATE" {
			continue
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("ca_file %s: %w", path, err)
		}
		certs = append(certs, cert)
	}
	if len(certs) == 0 {
		return nil, fmt.Errorf("ca_file %s: no PEM certificate found", path)
	}
	return certs, nil
}

// WithCAFile returns a copy of hc (nil means http.DefaultClient) whose TLS connections trust the CA
// certificates in caFile in addition to the roots hc already trusts (the system ones by default).
// An empty caFile returns hc unchanged. hc's transport must be an *http.Transport, possibly
// under Layers.
func WithCAFile(hc *http.Client, caFile string) (*http.Client, error) {
	if caFile == "" {
		return hc, nil
	}
	certs, err := ReadCAFile(caFile)
	if err != nil {
		return nil, err
	}
	if hc == nil {
		hc = http.DefaultClient
	}
	rt, err := trusting(hc.Transport, certs)
	if err != nil {
		return nil, fmt.Errorf("ca_file %s: %w", caFile, err)
	}
	cp := *hc
	cp.Transport = rt
	return &cp, nil
}

// trusting rebuilds rt over a copy of its *http.Transport that also trusts certs.
func trusting(rt http.RoundTripper, certs []*x509.Certificate) (http.RoundTripper, error) {
	switch t := rt.(type) {
	case nil:
		base, ok := http.DefaultTransport.(*http.Transport)
		if !ok {
			return nil, errors.New("the default HTTP transport is not an *http.Transport")
		}
		return trusting(base, certs)
	case *http.Transport:
		return transportTrusting(t, certs)
	case Layer:
		inner, err := trusting(t.Unwrap(), certs)
		if err != nil {
			return nil, err
		}
		return t.Over(inner), nil
	default:
		return nil, fmt.Errorf("cannot add a CA to the HTTP transport %T", rt)
	}
}

func transportTrusting(t *http.Transport, certs []*x509.Certificate) (*http.Transport, error) {
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if t.TLSClientConfig != nil {
		tlsCfg = t.TLSClientConfig.Clone()
	}
	pool, err := rootsPlus(tlsCfg.RootCAs, certs)
	if err != nil {
		return nil, err
	}
	tlsCfg.RootCAs = pool
	cp := t.Clone()
	cp.TLSClientConfig = tlsCfg
	return cp, nil
}

// rootsPlus returns a copy of roots (nil means the system roots) with certs added.
func rootsPlus(roots *x509.CertPool, certs []*x509.Certificate) (*x509.CertPool, error) {
	var pool *x509.CertPool
	if roots != nil {
		pool = roots.Clone()
	} else {
		sys, err := x509.SystemCertPool()
		if err != nil {
			return nil, fmt.Errorf("load system CA certificates: %w", err)
		}
		pool = sys
	}
	for _, c := range certs {
		pool.AddCert(c)
	}
	return pool, nil
}
