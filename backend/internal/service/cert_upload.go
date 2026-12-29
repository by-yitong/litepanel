package service

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"os"
	"path/filepath"
	"time"
)

// UploadedCert 手动上传证书的落盘结果。
type UploadedCert struct {
	CertPath  string    `json:"certPath"`
	KeyPath   string    `json:"keyPath"`
	Domains   []string  `json:"domains"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// StoreUploadedCert 校验并保存手动上传的证书+私钥(PEM):
// 先校验 PEM 格式、证书可解析、证书与私钥匹配,全部通过才落盘;
// 存 <DataDir>/nginx/certs/<证书指纹>/,目录 0700、文件 0600。
// 校验不过报错且不落任何文件。
func (s *WebsiteService) StoreUploadedCert(certPEM, keyPEM []byte) (*UploadedCert, error) {
	if len(certPEM) == 0 || len(keyPEM) == 0 {
		return nil, Errf(400, "证书与私钥都不能为空")
	}
	if len(certPEM) > 1<<20 || len(keyPEM) > 1<<20 {
		return nil, Errf(400, "证书/私钥文件过大(上限 1MB)")
	}
	block, _ := pem.Decode(certPEM)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, Errf(400, "证书不是有效的 PEM 格式")
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, Errf(400, "证书解析失败: %v", err)
	}
	keyBlock, _ := pem.Decode(keyPEM)
	if keyBlock == nil || (keyBlock.Type != "PRIVATE KEY" && keyBlock.Type != "RSA PRIVATE KEY" && keyBlock.Type != "EC PRIVATE KEY") {
		return nil, Errf(400, "私钥不是有效的 PEM 格式")
	}
	if _, err := tls.X509KeyPair(certPEM, keyPEM); err != nil {
		return nil, Errf(400, "证书与私钥不匹配: %v", err)
	}

	sum := sha256.Sum256(block.Bytes)
	dir := filepath.Join(s.Cfg.DataDir, "nginx", "certs", hex.EncodeToString(sum[:8]))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, Errf(500, "创建证书目录失败: %v", err)
	}
	_ = os.Chmod(dir, 0o700)
	certPath := filepath.Join(dir, "cert.pem")
	keyPath := filepath.Join(dir, "key.pem")
	if err := writeFileAtomic600(certPath, certPEM); err != nil {
		return nil, Errf(500, "保存证书失败: %v", err)
	}
	if err := writeFileAtomic600(keyPath, keyPEM); err != nil {
		_ = os.Remove(certPath)
		return nil, Errf(500, "保存私钥失败: %v", err)
	}
	domains := leaf.DNSNames
	if len(domains) == 0 && leaf.Subject.CommonName != "" {
		domains = []string{leaf.Subject.CommonName}
	}
	return &UploadedCert{CertPath: certPath, KeyPath: keyPath, Domains: domains, ExpiresAt: leaf.NotAfter}, nil
}

// writeFileAtomic600 临时文件+rename 原子落盘,权限 0600。
func writeFileAtomic600(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		os.Remove(tmpPath)
		return err
	}
	return os.Chmod(path, 0o600)
}
