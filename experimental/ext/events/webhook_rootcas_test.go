package events

import (
	"crypto/x509"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTLSEchoReceiver is an https receiver that echoes the verification
// challenge, signed by httptest's own CA. No system root trusts that CA.
func newTLSEchoReceiver(t *testing.T) *httptest.Server {
	t.Helper()
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(body, &m)
		challenge, _ := m["challenge"].(string)
		echoChallenge(w, challenge)
	}))
	t.Cleanup(ts.Close)
	return ts
}

func TestWebhookRootCAs_TrustedPrivateCAPassesHandshake(t *testing.T) {
	rcv := newTLSEchoReceiver(t)
	pool := x509.NewCertPool()
	pool.AddCert(rcv.Certificate())
	srv, _ := buildVerifyingStack(t, "alice", WithWebhookRootCAs(pool))

	resp := dispatchSubscribe(t, srv, webhookSubscribeParams(rcv.URL+"/hooks", generateSecret(), nil))
	require.Nil(t, resp.Error, "a receiver signed by a trusted private CA must verify: %+v", resp.Error)
}

func TestWebhookRootCAs_UntrustedPrivateCAFailsHandshake(t *testing.T) {
	rcv := newTLSEchoReceiver(t)
	srv, _ := buildVerifyingStack(t, "alice")

	resp := dispatchSubscribe(t, srv, webhookSubscribeParams(rcv.URL+"/hooks", generateSecret(), nil))
	require.NotNil(t, resp.Error, "with system roots only, the private CA must be refused")
	assert.Equal(t, ErrCodeCallbackEndpointError, resp.Error.Code)
}
