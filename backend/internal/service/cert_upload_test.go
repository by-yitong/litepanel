package service

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func selfSignedPEM(t *testing.T, domain string) (certPEM, keyPEM []byte) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: domain},
		DNSNames:     []string{domain},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM = pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	return certPEM, keyPEM
}

func TestStoreUploadedCert(t *testing.T) {
	ws := newTestWebsiteService(t)
	certPEM, keyPEM := selfSignedPEM(t, "up.example.com")

	res, err := ws.StoreUploadedCert(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Domains) != 1 || res.Domains[0] != "up.example.com" {
		t.Fatalf("domains=%v", res.Domains)
	}
	for _, p := range []string{res.CertPath, res.KeyPath} {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("%s perm=%o want 600", p, info.Mode().Perm())
		}
	}
	if info, _ := os.Stat(filepath.Dir(res.CertPath)); info.Mode().Perm() != 0o700 {
		t.Fatalf("cert dir perm=%o want 700", info.Mode().Perm())
	}

	// 不匹配的私钥 → 报错
	_, otherKey := selfSignedPEM(t, "other.example.com")
	if _, err := ws.StoreUploadedCert(certPEM, otherKey); err == nil {
		t.Fatal("证书私钥不匹配应报错")
	}
	// 非 PEM → 报错且不落盘新目录
	before, _ := filepath.Glob(filepath.Join(ws.Cfg.DataDir, "nginx", "certs", "*"))
	if _, err := ws.StoreUploadedCert([]byte("not pem"), keyPEM); err == nil {
		t.Fatal("非 PEM 证书应报错")
	}
	after, _ := filepath.Glob(filepath.Join(ws.Cfg.DataDir, "nginx", "certs", "*"))
	if len(after) != len(before) {
		t.Fatal("校验失败不应落盘")
	}
}
