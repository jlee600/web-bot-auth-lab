package gateway

import (
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const components = `("@method" "@request-target" "@authority" "signature-agent";key="sig1")`

var noncePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)

var inputPattern = regexp.MustCompile("^sig1=" + regexp.QuoteMeta(components) + `;created=([0-9]{1,12});expires=([0-9]{1,12});keyid="([A-Za-z0-9_-]{1,80})";alg="ed25519";tag="web-bot-auth"(?:;nonce="([A-Za-z0-9_-]{16,64})")?$`)

func params(id string, t time.Time) string {
	return fmt.Sprintf(components+`;created=%d;expires=%d;keyid="%s";alg="ed25519";tag="web-bot-auth"`, t.Unix(), t.Unix()+30, id)
}
func base(r *http.Request, agent, input string) []byte {
	return []byte(fmt.Sprintf("\"@method\": %s\n\"@request-target\": %s\n\"@authority\": %s\n\"signature-agent\";key=\"sig1\": %q\n\"@signature-params\": %s", r.Method, r.URL.RequestURI(), strings.ToLower(r.Host), agent, input))
}
func Sign(r *http.Request, agent, id string, key ed25519.PrivateKey, t time.Time) {
	sign(r, agent, key, params(id, t))
}

// SignWithNonce uses the same signature profile with a signed nonce parameter.
func SignWithNonce(r *http.Request, agent, id string, key ed25519.PrivateKey, t time.Time, nonce string) error {
	if !noncePattern.MatchString(nonce) {
		return fmt.Errorf("invalid nonce")
	}
	sign(r, agent, key, params(id, t)+`;nonce="`+nonce+`"`)
	return nil
}

func sign(r *http.Request, agent string, key ed25519.PrivateKey, input string) {
	r.Header.Set("Signature-Agent", fmt.Sprintf("sig1=%q", agent))
	r.Header.Set("Signature-Input", "sig1="+input)
	r.Header.Set("Signature", "sig1=:"+base64.StdEncoding.EncodeToString(ed25519.Sign(key, base(r, agent, input)))+":")
}

type Lookup func(*http.Request, string) (ed25519.PublicKey, error)

func Verified(r *http.Request, agent string, lookup Lookup, now time.Time) bool {
	_, ok := verify(r, agent, lookup, now)
	return ok
}

type signatureProof struct {
	nonce   string
	expires time.Time
}

func verify(r *http.Request, agent string, lookup Lookup, now time.Time) (signatureProof, bool) {
	if r.Method != "GET" || r.ContentLength != 0 || len(r.TransferEncoding) > 0 {
		return signatureProof{}, false
	}
	for _, h := range []string{"Signature-Agent", "Signature-Input", "Signature"} {
		if len(r.Header.Values(h)) != 1 {
			return signatureProof{}, false
		}
	}
	if r.Header.Get("Signature-Agent") != fmt.Sprintf("sig1=%q", agent) {
		return signatureProof{}, false
	}
	input := r.Header.Get("Signature-Input")
	m := inputPattern.FindStringSubmatch(input)
	if m == nil {
		return signatureProof{}, false
	}
	created, _ := strconv.ParseInt(m[1], 10, 64)
	expires, _ := strconv.ParseInt(m[2], 10, 64)
	if created > now.Unix() || expires <= now.Unix() || expires <= created || expires-created > 60 {
		return signatureProof{}, false
	}
	s := r.Header.Get("Signature")
	if len(s) < 8 || !strings.HasPrefix(s, "sig1=:") || !strings.HasSuffix(s, ":") {
		return signatureProof{}, false
	}
	sig, err := base64.StdEncoding.Strict().DecodeString(s[len("sig1=:") : len(s)-1])
	if err != nil || len(sig) != ed25519.SignatureSize {
		return signatureProof{}, false
	}
	k, err := lookup(r, m[3])
	if err != nil || len(k) != ed25519.PublicKeySize || !ed25519.Verify(k, base(r, agent, input[5:]), sig) {
		return signatureProof{}, false
	}
	return signatureProof{nonce: m[4], expires: time.Unix(expires, 0)}, true
}
