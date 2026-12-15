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

var inputPattern = regexp.MustCompile("^sig1=" + regexp.QuoteMeta(components) + `;created=([0-9]{1,12});expires=([0-9]{1,12});keyid="([A-Za-z0-9_-]{1,80})";alg="ed25519";tag="web-bot-auth"$`)

func params(id string, t time.Time) string {
	return fmt.Sprintf(components+`;created=%d;expires=%d;keyid="%s";alg="ed25519";tag="web-bot-auth"`, t.Unix(), t.Unix()+30, id)
}
func base(r *http.Request, agent, input string) []byte {
	return []byte(fmt.Sprintf("\"@method\": %s\n\"@request-target\": %s\n\"@authority\": %s\n\"signature-agent\";key=\"sig1\": %q\n\"@signature-params\": %s", r.Method, r.URL.RequestURI(), strings.ToLower(r.Host), agent, input))
}
func Sign(r *http.Request, agent, id string, key ed25519.PrivateKey, t time.Time) {
	input := params(id, t)
	r.Header.Set("Signature-Agent", fmt.Sprintf("sig1=%q", agent))
	r.Header.Set("Signature-Input", "sig1="+input)
	r.Header.Set("Signature", "sig1=:"+base64.StdEncoding.EncodeToString(ed25519.Sign(key, base(r, agent, input)))+":")
}

type Lookup func(*http.Request, string) (ed25519.PublicKey, error)

func Verified(r *http.Request, agent string, lookup Lookup, now time.Time) bool {
	if r.Method != "GET" || r.ContentLength != 0 || len(r.TransferEncoding) > 0 {
		return false
	}
	for _, h := range []string{"Signature-Agent", "Signature-Input", "Signature"} {
		if len(r.Header.Values(h)) != 1 {
			return false
		}
	}
	if r.Header.Get("Signature-Agent") != fmt.Sprintf("sig1=%q", agent) {
		return false
	}
	input := r.Header.Get("Signature-Input")
	m := inputPattern.FindStringSubmatch(input)
	if m == nil {
		return false
	}
	created, _ := strconv.ParseInt(m[1], 10, 64)
	expires, _ := strconv.ParseInt(m[2], 10, 64)
	if created > now.Unix() || expires <= now.Unix() || expires <= created || expires-created > 60 {
		return false
	}
	s := r.Header.Get("Signature")
	if len(s) < 8 || !strings.HasPrefix(s, "sig1=:") || !strings.HasSuffix(s, ":") {
		return false
	}
	sig, err := base64.StdEncoding.Strict().DecodeString(s[len("sig1=:") : len(s)-1])
	if err != nil || len(sig) != ed25519.SignatureSize {
		return false
	}
	k, err := lookup(r, m[3])
	return err == nil && len(k) == ed25519.PublicKeySize && ed25519.Verify(k, base(r, agent, input[5:]), sig)
}
