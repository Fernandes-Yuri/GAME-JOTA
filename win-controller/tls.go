package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"log"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type LocalTLSBundle struct {
	CertDir        string
	CACertPath     string
	ServerCertPath string
	ServerKeyPath  string
	CACertPEM      []byte

	mu      sync.Mutex
	tlsCert tls.Certificate
	knownIP map[string]net.IP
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
		if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() {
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

func activeLANIPStrings() []string {
	var out []string
	for _, ip := range collectLocalIPs() {
		if !ip.IsLoopback() {
			out = append(out, ip.String())
		}
	}
	return out
}

func parseLeafCert(srvCertPEM []byte) *x509.Certificate {
	block, _ := pem.Decode(srvCertPEM)
	if block == nil {
		return nil
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil
	}
	return cert
}

func mergeUniqueIPs(lists ...[]net.IP) ([]net.IP, map[string]net.IP) {
	seen := make(map[string]net.IP)
	var out []net.IP
	for _, list := range lists {
		for _, ip := range list {
			if ip == nil {
				continue
			}
			if v4 := ip.To4(); v4 != nil {
				ip = v4
			}
			k := ip.String()
			if _, ok := seen[k]; !ok {
				seen[k] = ip
				out = append(out, ip)
			}
		}
	}
	return out, seen
}

func ensureLocalTLS(certDir string, extraIPs ...string) (*LocalTLSBundle, error) {
	if err := os.MkdirAll(certDir, 0700); err != nil {
		return nil, err
	}
	caCertPath := filepath.Join(certDir, "ca.crt")
	caKeyPath := filepath.Join(certDir, "ca.key")
	srvCertPath := filepath.Join(certDir, "server.crt")
	srvKeyPath := filepath.Join(certDir, "server.key")

	var extraParsed []net.IP
	for _, raw := range extraIPs {
		for _, part := range strings.Split(raw, ",") {
			if ip := net.ParseIP(strings.TrimSpace(part)); ip != nil {
				extraParsed = append(extraParsed, ip)
			}
		}
	}
	requiredIPs, _ := mergeUniqueIPs(collectLocalIPs(), extraParsed)

	// Load existing leaf cert IPs so previously valid IPs (e.g. Wi-Fi IP while on Ethernet) stay valid!
	var previousCertIPs []net.IP
	var existingLeaf *x509.Certificate
	if srvPEM, err := os.ReadFile(srvCertPath); err == nil {
		if leaf := parseLeafCert(srvPEM); leaf != nil {
			existingLeaf = leaf
			previousCertIPs = leaf.IPAddresses
		}
	}
	allIPs, allIPMap := mergeUniqueIPs(requiredIPs, previousCertIPs)

	// Reuse existing server cert ONLY if it still has >30 days AND covers every required IP
	if caPEM, err1 := os.ReadFile(caCertPath); err1 == nil && existingLeaf != nil {
		if time.Until(existingLeaf.NotAfter) > 30*24*time.Hour {
			have := make(map[string]bool, len(existingLeaf.IPAddresses))
			for _, ip := range existingLeaf.IPAddresses {
				have[ip.String()] = true
			}
			allCovered := true
			for _, reqIP := range requiredIPs {
				if !have[reqIP.String()] {
					allCovered = false
					break
				}
			}
			if allCovered {
				if pair, errPair := tls.LoadX509KeyPair(srvCertPath, srvKeyPath); errPair == nil {
					return &LocalTLSBundle{
						CertDir:        certDir,
						CACertPath:     caCertPath,
						ServerCertPath: srvCertPath,
						ServerKeyPath:  srvKeyPath,
						CACertPEM:      caPEM,
						tlsCert:        pair,
						knownIP:        allIPMap,
					}, nil
				}
			}
		}
	}

	// 1. Reuse existing Local Root CA if present (so iOS devices NEVER have to reinstall CA!)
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

	// 2. Issue Server Cert signed by Local CA covering all current + historical LAN IPs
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

	dnsNames := []string{"localhost", "game-jota.local"}
	if hn, err := os.Hostname(); err == nil && strings.TrimSpace(hn) != "" {
		cleanHN := strings.ToLower(strings.TrimSpace(hn))
		dnsNames = append(dnsNames, cleanHN, cleanHN+".local")
	}

	commonName := "game-jota.local"
	var ipStrings []string
	for _, ip := range allIPs {
		ipStrings = append(ipStrings, ip.String())
		if commonName == "game-jota.local" {
			if v4 := ip.To4(); v4 != nil && !v4.IsLoopback() {
				commonName = v4.String()
			}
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
		DNSNames:              dnsNames,
		IPAddresses:           allIPs,
	}
	srvDER, err := x509.CreateCertificate(rand.Reader, srvTmpl, caTmpl, &srvKey.PublicKey, caKey)
	if err != nil {
		return nil, fmt.Errorf("create server cert: %w", err)
	}
	// Write fullchain (leaf + CA) so iOS webbookmarksd validates the chain cleanly
	var fullBuf bytes.Buffer
	fullBuf.Write(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srvDER}))
	fullBuf.Write(caPEM)
	srvPEM := fullBuf.Bytes()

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
	pair, err := tls.X509KeyPair(srvPEM, srvKeyPEM)
	if err != nil {
		return nil, err
	}
	log.Printf("[TLS] Issued server certificate covering IPs=%v DNS=%v", ipStrings, dnsNames)

	return &LocalTLSBundle{
		CertDir:        certDir,
		CACertPath:     caCertPath,
		ServerCertPath: srvCertPath,
		ServerKeyPath:  srvKeyPath,
		CACertPEM:      caPEM,
		tlsCert:        pair,
		knownIP:        allIPMap,
	}, nil
}

// GetCertificate dynamically expands server.crt on the fly if the PC switches IP
// (e.g. moving between Wi-Fi Jotinha and Ethernet Jotinha-EXT without restarting).
func (b *LocalTLSBundle) GetCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	var localIP string
	if hello != nil && hello.Conn != nil && hello.Conn.LocalAddr() != nil {
		host, _, err := net.SplitHostPort(hello.Conn.LocalAddr().String())
		if err == nil {
			if parsed := net.ParseIP(host); parsed != nil {
				if v4 := parsed.To4(); v4 != nil && !v4.IsLoopback() {
					localIP = v4.String()
				}
			}
		}
	}
	if localIP == "" && hello != nil && hello.ServerName != "" {
		if parsed := net.ParseIP(hello.ServerName); parsed != nil {
			if v4 := parsed.To4(); v4 != nil {
				localIP = v4.String()
			}
		}
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	if localIP != "" {
		if _, ok := b.knownIP[localIP]; !ok {
			log.Printf("[TLS] Detected new connection on LAN IP %s — auto-refreshing server certificate", localIP)
			if refreshed, err := ensureLocalTLS(b.CertDir, localIP); err == nil {
				b.tlsCert = refreshed.tlsCert
				b.knownIP = refreshed.knownIP
			}
		}
	}
	cert := b.tlsCert
	if hello != nil && hello.Conn != nil {
		log.Printf("[TLS-DIAG] certificate_selected peer=%s", hello.Conn.RemoteAddr())
	}
	return &cert, nil
}
