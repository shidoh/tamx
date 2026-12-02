package client_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/client"
)

type plainRT struct{}

func (plainRT) RoundTrip(*http.Request) (*http.Response, error) { return nil, http.ErrNotSupported }

func TestWithCAFileRefusesUnknownTransport(t *testing.T) {
	ts := newTLSServer(t)
	ca := filepath.Join(t.TempDir(), "ca.pem")
	require.NoError(t, os.WriteFile(ca, ts.pem, 0o600))

	_, err := client.WithCAFile(&http.Client{Transport: plainRT{}}, ca)
	require.ErrorContains(t, err, "ca.pem")
	require.ErrorContains(t, err, "cannot add a CA")

	hc, err := client.WithCAFile(nil, "")
	require.NoError(t, err)
	require.Nil(t, hc)
}

func TestWithCAFileKeepsExistingRoots(t *testing.T) {
	a, b := newTLSServer(t), newTLSServer(t)
	ca := filepath.Join(t.TempDir(), "ca.pem")
	require.NoError(t, os.WriteFile(ca, b.pem, 0o600))

	_, err := a.srv.Client().Get(b.srv.URL)
	require.ErrorContains(t, err, "certificate", "the servers must not share a CA")

	// a.Client() already trusts a's certificate; adding b's must not drop it
	hc, err := client.WithCAFile(a.srv.Client(), ca)
	require.NoError(t, err)
	for _, url := range []string{a.srv.URL, b.srv.URL} {
		resp, err := hc.Get(url)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
	}
}

type tlsServer struct {
	srv *httptest.Server
	pem []byte
}

// newTLSServer starts an HTTPS server whose certificate is its own CA, made for this test only.
func newTLSServer(t *testing.T) tlsServer {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "tamx test CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IPAddresses:           []net.IP{net.IPv4(127, 0, 0, 1)},
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return tlsServer{srv: srv, pem: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})}
}
