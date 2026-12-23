package tool

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"math/big"
	"net"
	"strings"
	"time"

	"github.com/Autumn-27/norma/permission"
)

// NewCertInspect builds the CertInspect tool: fetch and inspect a TLS
// certificate chain without openssl.
func NewCertInspect() CoreTool {
	return Build(Spec{
		Name:        "CertInspect",
		Description: "Fetch and inspect the TLS certificate chain from a host using crypto/tls. No openssl required.",
		Schema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"host":        map[string]any{"type": "string", "description": "Hostname (or host:port, default port 443)."},
				"timeout_ms":  map[string]any{"type": "integer", "description": "Timeout in ms (default 10000)."},
				"skip_verify": map[string]any{"type": "boolean", "description": "Skip chain verification for self-signed certs (default false)."},
			},
			"required": []any{"host"},
		},
		ReadOnly:   always,
		Concurrent: always,
		Permissions: func(_ context.Context, input json.RawMessage, _ permission.Context) permission.Decision {
			var in struct {
				Host string `json:"host"`
			}
			_ = json.Unmarshal(input, &in)
			return permission.AskUser("TLS cert inspect: " + in.Host)
		},
		Run: runCertInspect,
	})
}

func runCertInspect(ctx context.Context, input json.RawMessage, _ *ToolContext) (Result, error) {
	var in struct {
		Host       string `json:"host"`
		TimeoutMS  int    `json:"timeout_ms"`
		SkipVerify bool   `json:"skip_verify"`
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return Result{}, err
	}
	if strings.TrimSpace(in.Host) == "" {
		return Errorf("Error: host is required"), nil
	}

	addr := in.Host
	if !strings.Contains(addr, ":") {
		addr += ":443"
	}

	timeout := 10 * time.Second
	if in.TimeoutMS > 0 {
		timeout = time.Duration(in.TimeoutMS) * time.Millisecond
	}

	tctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	dialer := &net.Dialer{}
	rawConn, err := dialer.DialContext(tctx, "tcp", addr)
	if err != nil {
		return Errorf(fmt.Sprintf("Error connecting to %s: %v", addr, err)), nil
	}
	defer rawConn.Close()

	sniHost := in.Host
	if h, _, err2 := net.SplitHostPort(in.Host); err2 == nil {
		sniHost = h
	}

	tlsCfg := &tls.Config{
		ServerName:         sniHost,
		InsecureSkipVerify: in.SkipVerify, //nolint:gosec // intentional, controlled by caller
	}
	tlsConn := tls.Client(rawConn, tlsCfg)
	if err := tlsConn.HandshakeContext(tctx); err != nil {
		return Errorf(fmt.Sprintf("Error TLS handshake: %v", err)), nil
	}
	defer tlsConn.Close()

	state := tlsConn.ConnectionState()
	now := time.Now()

	type certInfo struct {
		Subject           string   `json:"subject"`
		Issuer            string   `json:"issuer"`
		SAN               []string `json:"san"`
		NotBefore         string   `json:"not_before"`
		NotAfter          string   `json:"not_after"`
		Expired           bool     `json:"expired"`
		DaysLeft          int      `json:"days_left"`
		FingerprintSHA256 string   `json:"fingerprint_sha256"`
		IsCA              bool     `json:"is_ca"`
		SerialNumber      string   `json:"serial_number"`
	}

	var chain []certInfo
	for _, cert := range state.PeerCertificates {
		daysLeft := int(cert.NotAfter.Sub(now).Hours() / 24)
		sum := sha256.Sum256(cert.Raw)
		pairs := make([]string, len(sum))
		for i, bv := range sum {
			pairs[i] = fmt.Sprintf("%02X", bv)
		}
		fp := strings.Join(pairs, ":")

		var sans []string
		sans = append(sans, cert.DNSNames...)
		for _, ip := range cert.IPAddresses {
			sans = append(sans, ip.String())
		}
		if sans == nil {
			sans = []string{}
		}

		chain = append(chain, certInfo{
			Subject:           cert.Subject.String(),
			Issuer:            cert.Issuer.String(),
			SAN:               sans,
			NotBefore:         cert.NotBefore.UTC().Format(time.RFC3339),
			NotAfter:          cert.NotAfter.UTC().Format(time.RFC3339),
			Expired:           now.After(cert.NotAfter),
			DaysLeft:          daysLeft,
			FingerprintSHA256: fp,
			IsCA:              cert.IsCA,
			SerialNumber:      new(big.Int).Set(cert.SerialNumber).String(),
		})
	}
	if chain == nil {
		chain = []certInfo{}
	}

	out := map[string]any{
		"host":                in.Host,
		"chain":               chain,
		"negotiated_protocol": tlsVersionString(state.Version),
		"cipher_suite":        tls.CipherSuiteName(state.CipherSuite),
	}
	b, _ := json.Marshal(out)
	return Text(string(b)), nil
}

func tlsVersionString(v uint16) string {
	switch v {
	case tls.VersionTLS10:
		return "TLS 1.0"
	case tls.VersionTLS11:
		return "TLS 1.1"
	case tls.VersionTLS12:
		return "TLS 1.2"
	case tls.VersionTLS13:
		return "TLS 1.3"
	default:
		return fmt.Sprintf("unknown (0x%04x)", v)
	}
}
