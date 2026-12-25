package main

import (
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTLSEchoReceiver answers the verification challenge over https, with a
// certificate signed by httptest's own CA.
func newTLSEchoReceiver(t *testing.T) *httptest.Server {
	t.Helper()
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(body, &m)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"challenge": m["challenge"]})
	}))
	t.Cleanup(ts.Close)
	return ts
}

// withConformanceCA sets --conformance-ca for one test.
func withConformanceCA(t *testing.T, path string) {
	t.Helper()
	prev := conformanceCA
	conformanceCA = path
	t.Cleanup(func() { conformanceCA = prev })
}

func writeCA(t *testing.T, ts *httptest.Server) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ca.pem")
	block := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ts.Certificate().Raw})
	require.NoError(t, os.WriteFile(path, block, 0o600))
	return path
}

// subscribeAfterAllowing lifts the loopback guard for the receiver's origin,
// the way the suite does, then subscribes to it.
func subscribeAfterAllowing(t *testing.T, receiver *httptest.Server) error {
	t.Helper()
	c := newConformanceTestClient(t)
	_, err := c.ToolCall(t.Context(), "events_conformance_allow_callback_origin", map[string]any{"origin": receiver.URL})
	require.NoError(t, err)
	return conformanceSubscribe(t, c, receiver.URL+"/mcp-events")
}

func TestConformanceCA_TrustedReceiverVerifies(t *testing.T) {
	receiver := newTLSEchoReceiver(t)
	withConformanceCA(t, writeCA(t, receiver))
	require.NoError(t, subscribeAfterAllowing(t, receiver))
}

func TestConformanceCA_WithoutFlagReceiverIsRefused(t *testing.T) {
	receiver := newTLSEchoReceiver(t)
	withConformanceCA(t, "")
	err := subscribeAfterAllowing(t, receiver)
	require.Error(t, err)
	assert.Equal(t, -32027, unwrapRPC(err).Code)
}

func TestConformanceCA_FileWithoutCertificateIsAnError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ca.pem")
	require.NoError(t, os.WriteFile(path, []byte("not a certificate"), 0o600))
	withConformanceCA(t, path)
	_, err := conformanceCAOptions()
	assert.ErrorContains(t, err, "holds no PEM certificate")
}
