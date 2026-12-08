package fakeapi

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// _domainCheck is where claude's WebFetch asks Anthropic whether a host may be fetched, before it
// fetches.
const _domainCheck = "api.anthropic.com:443"

// pages is the HTTPS side of the fake: the pages tests serve, and the answer to claude's domain check.
// Its certificate, for api.anthropic.com and 127.0.0.1, is what Env makes claude trust.
type pages struct {
	cert tls.Certificate
	ca   string // the certificate as PEM, in a file
	srv  *httptest.Server
	body map[string]string // by path
}

// newPages makes the certificate and its file; the server starts with the first page or check.
func newPages(t testing.TB) *pages {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("fakeapi: page key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "fakeapi"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, IsCA: true, BasicConstraintsValid: true,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:    []string{"api.anthropic.com"}, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("fakeapi: page certificate: %v", err)
	}
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatalf("fakeapi: write %s: %v", ca, err)
	}
	return &pages{cert: tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, ca: ca,
		body: map[string]string{}}
}

// startPages starts the HTTPS server if it isn't started; mu is held.
func (s *Server) startPages() *httptest.Server {
	if s.pages.srv != nil {
		return s.pages.srv
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		body, ok := s.pages.body[r.URL.Path]
		s.mu.Unlock()
		switch {
		case r.URL.Path == "/api/web/domain_info":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"can_fetch":true}`)
		case ok:
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, body)
		default:
			http.NotFound(w, r)
		}
	}))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{s.pages.cert}}
	srv.StartTLS()
	s.t.Cleanup(srv.Close)
	s.pages.srv = srv
	return srv
}

// Page serves body as a web page over HTTPS and returns its URL, on 127.0.0.1. claude trusts the
// page's certificate (Env sets NODE_EXTRA_CA_CERTS), and the call it makes to api.anthropic.com
// before a fetch is answered here, through the proxy this fake is: it is the one off-host call this
// fake lets through.
func (s *Server) Page(body string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	srv := s.startPages()
	path := fmt.Sprintf("/page-%d", len(s.pages.body)+1)
	s.pages.body[path] = body
	return srv.URL + path
}

// tunnel answers a CONNECT to api.anthropic.com by joining it to the HTTPS server.
func (s *Server) tunnel(w http.ResponseWriter) {
	s.mu.Lock()
	addr := s.startPages().Listener.Addr().String()
	s.mu.Unlock()
	hj, ok := w.(http.Hijacker)
	if !ok {
		s.unexpected(w, "CONNECT %s: can't hijack", _domainCheck)
		return
	}
	client, _, err := hj.Hijack()
	if err != nil {
		return
	}
	server, err := net.Dial("tcp", addr)
	if err != nil {
		_ = client.Close()
		return
	}
	_, _ = io.WriteString(client, "HTTP/1.1 200 Connection Established\r\n\r\n")
	go func() {
		_, _ = io.Copy(server, client)
		_ = server.Close()
	}()
	_, _ = io.Copy(client, server)
	_ = client.Close()
}
