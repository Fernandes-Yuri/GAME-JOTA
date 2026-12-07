package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha1"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"
)

type LocalTLSBundle struct {
	CACertPath     string
	ServerCertPath string
	ServerKeyPath  string
	CACertPEM      []byte
}

func collectLocalIPs() []net.IP {
	seen := map[string]bool{
		"127.0.0.1": true,
	}
	ips := []net.IP{net.ParseIP("127.0.0.1")}
	ifaces, err := net.InterfaceAddrs()
	if err != nil {
		return ips
	}
	for _, addr := range ifaces {
		var ip net.IP
		switch v := addr.(type) {
		case *net.IPNet:
			ip = v.IP
		case *net.IPAddr:
			ip = v.IP
		}
		if ip == nil {
			continue
		}
		ip4 := ip.To4()
		if ip4 == nil || ip4.IsLoopback() {
			continue
		}
		key := ip4.String()
		if !seen[key] {
			seen[key] = true
			ips = append(ips, ip4)
		}
	}
	return ips
}

func ensureLocalTLS(certDir string, extraIPs ...string) (*LocalTLSBundle, error) {
	if err := os.MkdirAll(certDir, 0700); err != nil {
		return nil, err
	}
	caCertPath := filepath.Join(certDir, "ca.crt")
	caKeyPath := filepath.Join(certDir, "ca.key")
	srvCertPath := filepath.Join(certDir, "server.crt")
	srvKeyPath := filepath.Join(certDir, "server.key")

	// Reuse existing valid cert bundle if all files exist
	if caPEM, err1 := os.ReadFile(caCertPath); err1 == nil {
		if _, err2 := os.Stat(srvCertPath); err2 == nil {
			if _, err3 := os.Stat(srvKeyPath); err3 == nil {
				return &LocalTLSBundle{
					CACertPath:     caCertPath,
					ServerCertPath: srvCertPath,
					ServerKeyPath:  srvKeyPath,
					CACertPEM:      caPEM,
				}, nil
			}
		}
	}

	// 1. Reuse existing Local Root CA if present, otherwise generate a new one
	var caKey *ecdsa.PrivateKey
	var caTmpl *x509.Certificate
	var caPEM []byte
	now := time.Now().Add(-10 * time.Minute)

	if existingCAPEM, err1 := os.ReadFile(caCertPath); err1 == nil {
		if existingKeyPEM, err2 := os.ReadFile(caKeyPath); err2 == nil {
			if cBlock, _ := pem.Decode(existingCAPEM); cBlock != nil {
				if kBlock, _ := pem.Decode(existingKeyPEM); kBlock != nil {
					if parsedCA, err3 := x509.ParseCertificate(cBlock.Bytes); err3 == nil {
						if parsedKey, err4 := x509.ParseECPrivateKey(kBlock.Bytes); err4 == nil {
							caTmpl = parsedCA
							caKey = parsedKey
							caPEM = existingCAPEM
						}
					}
				}
			}
		}
	}

	if caKey == nil || caTmpl == nil {
		var err error
		caKey, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return nil, fmt.Errorf("generate CA key: %w", err)
		}
		caSerial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
		if err != nil {
			return nil, err
		}
		caPubBytes, _ := x509.MarshalPKIXPublicKey(&caKey.PublicKey)
		caSKI := sha1.Sum(caPubBytes)
		caTmpl = &x509.Certificate{
			SerialNumber: caSerial,
			Subject: pkix.Name{
				CommonName:   "GAME-JOTA Local CA",
				Organization: []string{"GAME-JOTA"},
			},
			NotBefore:             now,
			NotAfter:              now.Add(10 * 365 * 24 * time.Hour),
			KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
			BasicConstraintsValid: true,
			IsCA:                  true,
			MaxPathLen:            1,
			SubjectKeyId:          caSKI[:],
		}
		caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
		if err != nil {
			return nil, fmt.Errorf("create CA cert: %w", err)
		}
		caPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
		caKeyDER, err := x509.MarshalECPrivateKey(caKey)
		if err != nil {
			return nil, err
		}
		caKeyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: caKeyDER})
		if err := os.WriteFile(caCertPath, caPEM, 0644); err != nil {
			return nil, err
		}
		if err := os.WriteFile(caKeyPath, caKeyPEM, 0600); err != nil {
			return nil, err
		}
	}

	// 2. Generate Server Cert signed by Local CA (valid 800 days max for iOS 15)
	srvKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate server key: %w", err)
	}
	srvSerial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, err
	}
	srvPubBytes, _ := x509.MarshalPKIXPublicKey(&srvKey.PublicKey)
	srvSKI := sha1.Sum(srvPubBytes)
	caPubBytes, _ := x509.MarshalPKIXPublicKey(&caKey.PublicKey)
	caAKI := sha1.Sum(caPubBytes)
	aki := caTmpl.SubjectKeyId
	if len(aki) == 0 {
		aki = caAKI[:]
	}

	ips := collectLocalIPs()
	for _, raw := range extraIPs {
		if ip := net.ParseIP(raw); ip != nil {
			ips = append(ips, ip)
		}
	}
	commonName := "game-jota.local"
	for _, ip := range ips {
		if v4 := ip.To4(); v4 != nil && !v4.IsLoopback() {
			commonName = v4.String()
			break
		}
	}
	srvTmpl := &x509.Certificate{
		SerialNumber: srvSerial,
		Subject: pkix.Name{
			CommonName:   commonName,
			Organization: []string{"GAME-JOTA"},
		},
		NotBefore:             now,
		NotAfter:              now.Add(800 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		SubjectKeyId:          srvSKI[:],
		AuthorityKeyId:        aki,
		DNSNames:              []string{"localhost", "game-jota.local"},
		IPAddresses:           ips,
	}
	srvDER, err := x509.CreateCertificate(rand.Reader, srvTmpl, caTmpl, &srvKey.PublicKey, caKey)
	if err != nil {
		return nil, fmt.Errorf("create server cert: %w", err)
	}
	// Write fullchain (leaf + CA) so iOS webbookmarksd validates the chain cleanly
	srvPEM := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srvDER}), caPEM...)
	srvKeyDER, err := x509.MarshalECPrivateKey(srvKey)
	if err != nil {
		return nil, err
	}
	srvKeyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: srvKeyDER})

	if err := os.WriteFile(srvCertPath, srvPEM, 0644); err != nil {
		return nil, err
	}
	if err := os.WriteFile(srvKeyPath, srvKeyPEM, 0600); err != nil {
		return nil, err
	}
	return &LocalTLSBundle{
		CACertPath:     caCertPath,
		ServerCertPath: srvCertPath,
		ServerKeyPath:  srvKeyPath,
		CACertPEM:      caPEM,
	}, nil
}
