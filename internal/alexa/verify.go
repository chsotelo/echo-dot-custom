package alexa

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"
)

// Amazon's rules for self-hosted skill endpoints:
// https://developer.amazon.com/docs/custom-skills/host-a-custom-skill-as-a-web-service.html

const (
	certHost   = "s3.amazonaws.com"
	certPrefix = "/echo.api/"
	certSAN    = "echo-api.amazon.com"
	MaxSkew    = 150 * time.Second
)

// ValidCertURL checks the SignatureCertChainUrl header the way Amazon specifies.
func ValidCertURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return errors.New("cert url: scheme is not https")
	}
	if !strings.EqualFold(u.Hostname(), certHost) {
		return errors.New("cert url: wrong host")
	}
	if p := u.Port(); p != "" && p != "443" {
		return errors.New("cert url: wrong port")
	}
	if !strings.HasPrefix(path.Clean(u.Path), certPrefix) {
		return errors.New("cert url: wrong path")
	}
	return nil
}

// CheckTimestamp rejects requests older or newer than 150 seconds.
func CheckTimestamp(ts string, now time.Time) error {
	t, err := time.Parse(time.RFC3339, ts)
	if err != nil {
		return fmt.Errorf("timestamp: %w", err)
	}
	if d := now.Sub(t); d > MaxSkew || d < -MaxSkew {
		return fmt.Errorf("timestamp off by %s", d.Round(time.Second))
	}
	return nil
}

// Verifier checks that a request was signed by Alexa.
type Verifier struct {
	Roots *x509.CertPool               // nil: system roots
	Fetch func(string) ([]byte, error) // nil: HTTPS GET
	Now   func() time.Time

	mu    sync.Mutex
	cache map[string]*x509.Certificate
}

func (v *Verifier) now() time.Time {
	if v.Now != nil {
		return v.Now()
	}
	return time.Now()
}

// Verify checks the Signature-256 header over body with the leaf of the chain at
// SignatureCertChainUrl.
func (v *Verifier) Verify(h http.Header, body []byte) error {
	certURL := h.Get("SignatureCertChainUrl")
	if err := ValidCertURL(certURL); err != nil {
		return err
	}
	sig, err := base64.StdEncoding.DecodeString(h.Get("Signature-256"))
	if err != nil || len(sig) == 0 {
		return errors.New("signature: missing or not base64")
	}
	leaf, err := v.leaf(certURL)
	if err != nil {
		return err
	}
	pub, ok := leaf.PublicKey.(*rsa.PublicKey)
	if !ok {
		return errors.New("signature: cert key is not RSA")
	}
	sum := sha256.Sum256(body)
	if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, sum[:], sig); err != nil {
		return errors.New("signature: does not match body")
	}
	return nil
}

func (v *Verifier) leaf(certURL string) (*x509.Certificate, error) {
	v.mu.Lock()
	if c := v.cache[certURL]; c != nil && v.now().Before(c.NotAfter) {
		v.mu.Unlock()
		return c, nil
	}
	v.mu.Unlock()

	fetch := v.Fetch
	if fetch == nil {
		fetch = httpsGet
	}
	pemData, err := fetch(certURL)
	if err != nil {
		return nil, fmt.Errorf("cert chain: %w", err)
	}
	var certs []*x509.Certificate
	for {
		var b *pem.Block
		b, pemData = pem.Decode(pemData)
		if b == nil {
			break
		}
		if b.Type != "CERTIFICATE" {
			continue
		}
		c, err := x509.ParseCertificate(b.Bytes)
		if err != nil {
			return nil, fmt.Errorf("cert chain: %w", err)
		}
		certs = append(certs, c)
	}
	if len(certs) == 0 {
		return nil, errors.New("cert chain: no certificates")
	}
	inter := x509.NewCertPool()
	for _, c := range certs[1:] {
		inter.AddCert(c)
	}
	leaf := certs[0]
	if _, err := leaf.Verify(x509.VerifyOptions{
		DNSName:       certSAN,
		Roots:         v.Roots,
		Intermediates: inter,
		CurrentTime:   v.now(),
		KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
	}); err != nil {
		return nil, fmt.Errorf("cert chain: %w", err)
	}
	v.mu.Lock()
	if v.cache == nil {
		v.cache = map[string]*x509.Certificate{}
	}
	v.cache[certURL] = leaf
	v.mu.Unlock()
	return leaf, nil
}

func httpsGet(u string) ([]byte, error) {
	c := &http.Client{Timeout: 5 * time.Second}
	resp, err := c.Get(u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET: %s", resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 64<<10))
}
